package executor

import (
	"strings"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// Kimi can answer a Responses request with HTTP 200 and then report the
// failure inside the stream. That must fail the stream, as on the chat path,
// instead of reaching the client as an ordinary event.
func TestKimiExecutorResponsesStreamSurfacesInStreamFailure(t *testing.T) {
	failures := map[string]string{
		"response.failed": `data: {"type":"response.failed","response":{"id":"resp_1","status":"failed","error":{"code":"rate_limit_exceeded","message":"engine overloaded"}}}` + "\n\n",
		"error event":     `data: {"type":"error","code":"rate_limit_exceeded","message":"engine overloaded"}` + "\n\n",
	}
	for name, failure := range failures {
		t.Run(name, func(t *testing.T) {
			sse := `data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress","error":null}}` + "\n\n" + failure
			ctx, capture := kimiChatStreamTestContext(t, "kimi-responses-stream-failure-"+strings.ReplaceAll(name, " ", "-"), sse)
			payload := []byte(`{"model":"kimi-k2.8","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}]}`)
			result, err := NewKimiExecutor(&config.Config{}).ExecuteStream(ctx,
				&cliproxyauth.Auth{Provider: "kimi", Attributes: map[string]string{}, Metadata: map[string]any{"access_token": "test-key"}},
				cliproxyexecutor.Request{Model: "kimi-k2.8", Payload: payload},
				cliproxyexecutor.Options{SourceFormat: sdktranslator.FormatOpenAIResponse, ResponseFormat: sdktranslator.FormatOpenAIResponse, OriginalRequest: payload, Stream: true})
			if err != nil {
				t.Fatalf("ExecuteStream() error = %v", err)
			}

			var streamErr error
			var forwarded strings.Builder
			for chunk := range result.Chunks {
				if chunk.Err != nil {
					streamErr = chunk.Err
					continue
				}
				forwarded.Write(chunk.Payload)
			}
			if streamErr == nil {
				t.Fatalf("no chunk error for the in-stream failure; forwarded = %q", forwarded.String())
			}
			if !strings.Contains(streamErr.Error(), "engine overloaded") {
				t.Fatalf("chunk error = %q, want the upstream failure payload", streamErr.Error())
			}
			if strings.Contains(forwarded.String(), "engine overloaded") {
				t.Fatalf("failure was forwarded to the client as an ordinary event: %q", forwarded.String())
			}
			if record := capture.await(t); !record.Failed {
				t.Fatalf("usage record Failed = false, want true for a stream that ended in a failure")
			}
		})
	}
}
