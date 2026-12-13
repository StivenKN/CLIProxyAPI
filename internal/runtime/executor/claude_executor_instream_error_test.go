package executor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// An accepted Claude stream that Anthropic ends with an overload or internal
// error, or that closes before message_stop, is not the credential's fault: the
// next request must still reach upstream instead of failing on a local cooldown.
// A rate limit in the stream still cools the credential.
func TestClaudeStreamFailureCooldownByCause(t *testing.T) {
	const start = "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-opus-5","stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n"
	const okStream = start +
		"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}` + "\n\n" +
		"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
	errorEvent := func(errorType string) string {
		return start + "event: error\n" + `data: {"type":"error","error":{"type":"` + errorType + `","message":"x"}}` + "\n\n"
	}
	cases := []struct {
		name        string
		firstStream string
		wantCooled  bool
	}{
		{name: "overloaded_error", firstStream: errorEvent("overloaded_error")},
		{name: "api_error", firstStream: errorEvent("api_error")},
		{name: "closed before message_stop", firstStream: start +
			"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
			"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"partial"}}` + "\n\n"},
		{name: "rate_limit_error", firstStream: errorEvent("rate_limit_error"), wantCooled: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if hits.Add(1) == 1 {
					_, _ = fmt.Fprint(w, tc.firstStream)
					return
				}
				_, _ = fmt.Fprint(w, okStream)
			}))
			defer server.Close()

			manager := cliproxyauth.NewManager(nil, nil, nil)
			manager.SetRetryConfig(0, 0, 0)
			manager.RegisterExecutor(NewClaudeExecutor(&config.Config{}))
			auth := &cliproxyauth.Auth{
				ID:         uuid.NewString(),
				Provider:   "claude",
				Attributes: map[string]string{"api_key": "test-key", "base_url": server.URL},
			}
			registry.GetGlobalRegistry().RegisterClient(auth.ID, "claude", []*registry.ModelInfo{{ID: "claude-opus-5"}})
			t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(auth.ID) })
			if _, errRegister := manager.Register(context.Background(), auth); errRegister != nil {
				t.Fatalf("register auth: %v", errRegister)
			}

			stream := func() (errStart, errChunk error) {
				res, errExec := manager.ExecuteStream(context.Background(), []string{"claude"}, cliproxyexecutor.Request{
					Model:   "claude-opus-5",
					Payload: []byte(`{"model":"claude-opus-5","max_tokens":16,"messages":[{"role":"user","content":"hi"}],"stream":true}`),
				}, cliproxyexecutor.Options{Stream: true, SourceFormat: sdktranslator.FormatClaude, ResponseFormat: sdktranslator.FormatClaude})
				if errExec != nil {
					return errExec, nil
				}
				for chunk := range res.Chunks {
					if chunk.Err != nil {
						errChunk = chunk.Err
					}
				}
				return nil, errChunk
			}

			if errStart, errChunk := stream(); errStart == nil && errChunk == nil {
				t.Fatal("first stream succeeded, want a stream failure")
			}
			errStart, errChunk := stream()
			reachedUpstream := hits.Load() == 2
			if tc.wantCooled {
				if reachedUpstream {
					t.Fatalf("second request reached upstream, want the credential cooled")
				}
				return
			}
			if !reachedUpstream || errStart != nil || errChunk != nil {
				t.Fatalf("second request: hits=%d startErr=%v chunkErr=%v, want it served upstream", hits.Load(), errStart, errChunk)
			}
		})
	}
}

// Before any payload reaches the client, an Anthropic overload must stay
// retryable: the second credential serves the request.
func TestClaudeOverloadBeforeClientPayloadFailsOver(t *testing.T) {
	const overloadedFirst = "event: error\n" + `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n"
	const okStream = "event: message_start\n" +
		`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-opus-5","stop_reason":null,"usage":{"input_tokens":1,"output_tokens":1}}}` + "\n\n" +
		"event: content_block_start\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}` + "\n\n" +
		"event: content_block_stop\n" + `data: {"type":"content_block_stop","index":0}` + "\n\n" +
		"event: message_delta\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}` + "\n\n" +
		"event: message_stop\n" + `data: {"type":"message_stop"}` + "\n\n"
	cases := []struct {
		name   string
		stream bool
		source sdktranslator.Format
	}{
		{name: "non-stream OpenAI chat", source: sdktranslator.FormatOpenAI},
		{name: "Responses stream, overload as first event", stream: true, source: sdktranslator.FormatOpenAIResponse},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if hits.Add(1) == 1 {
					_, _ = fmt.Fprint(w, overloadedFirst)
					return
				}
				_, _ = fmt.Fprint(w, okStream)
			}))
			defer server.Close()

			manager := cliproxyauth.NewManager(nil, nil, nil)
			manager.SetRetryConfig(0, 0, 0)
			manager.RegisterExecutor(NewClaudeExecutor(&config.Config{}))
			for range 2 {
				auth := &cliproxyauth.Auth{
					ID:         uuid.NewString(),
					Provider:   "claude",
					Attributes: map[string]string{"api_key": "test-key", "base_url": server.URL},
				}
				registry.GetGlobalRegistry().RegisterClient(auth.ID, "claude", []*registry.ModelInfo{{ID: "claude-opus-5"}})
				authID := auth.ID
				t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(authID) })
				if _, errRegister := manager.Register(context.Background(), auth); errRegister != nil {
					t.Fatalf("register auth: %v", errRegister)
				}
			}

			payload := []byte(`{"model":"claude-opus-5","messages":[{"role":"user","content":"hi"}]}`)
			if tc.source == sdktranslator.FormatOpenAIResponse {
				payload = []byte(`{"model":"claude-opus-5","input":"hi","stream":true}`)
			}
			req := cliproxyexecutor.Request{Model: "claude-opus-5", Payload: payload}
			opts := cliproxyexecutor.Options{Stream: tc.stream, SourceFormat: tc.source, ResponseFormat: tc.source, OriginalRequest: payload}
			var errRequest error
			if tc.stream {
				res, errExec := manager.ExecuteStream(context.Background(), []string{"claude"}, req, opts)
				errRequest = errExec
				if errExec == nil {
					for chunk := range res.Chunks {
						if chunk.Err != nil {
							errRequest = chunk.Err
						}
					}
				}
			} else {
				_, errRequest = manager.Execute(context.Background(), []string{"claude"}, req, opts)
			}
			if errRequest != nil || hits.Load() != 2 {
				t.Fatalf("err=%v hits=%d, want the second credential to serve the request", errRequest, hits.Load())
			}
		})
	}
}
