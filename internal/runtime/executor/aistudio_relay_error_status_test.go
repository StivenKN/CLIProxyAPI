package executor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/wsrelay"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// startAIStudioRelayErrorClient connects a fake AI Studio relay client that
// answers the first request with a relay error message carrying status.
func startAIStudioRelayErrorClient(t *testing.T, status int) (*wsrelay.Manager, string, <-chan error) {
	t.Helper()
	authID := t.Name()
	connected := make(chan struct{})
	relay := wsrelay.NewManager(wsrelay.Options{
		ProviderFactory: func(*http.Request) (string, error) { return authID, nil },
		OnConnected:     func(string) { close(connected) },
	})
	server := httptest.NewServer(relay.Handler())
	conn, _, errDial := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+relay.Path(), nil)
	if errDial != nil {
		server.Close()
		t.Fatal(errDial)
	}
	t.Cleanup(func() {
		if errClose := conn.Close(); errClose != nil {
			t.Error(errClose)
		}
		if errStop := relay.Stop(context.Background()); errStop != nil {
			t.Error(errStop)
		}
		server.Close()
	})
	<-connected
	clientDone := make(chan error, 1)
	go func() {
		var request wsrelay.Message
		if errReadJSON := conn.ReadJSON(&request); errReadJSON != nil {
			clientDone <- errReadJSON
			return
		}
		clientDone <- conn.WriteJSON(wsrelay.Message{
			ID:      request.ID,
			Type:    wsrelay.MessageTypeError,
			Payload: map[string]any{"error": "RESOURCE_EXHAUSTED", "status": status},
		})
	}()
	return relay, authID, clientDone
}

func TestAIStudioRelayErrorStatusNonStream(t *testing.T) {
	relay, authID, clientDone := startAIStudioRelayErrorClient(t, http.StatusTooManyRequests)
	executor := NewAIStudioExecutor(&config.Config{}, "aistudio", relay)
	auth := &cliproxyauth.Auth{ID: authID, Provider: "aistudio"}
	payload := []byte(`{"input":"hello"}`)
	_, err := executor.Execute(t.Context(), auth, cliproxyexecutor.Request{Model: "gemini-3.7-flash", Payload: payload}, cliproxyexecutor.Options{
		SourceFormat: sdktranslator.FormatOpenAIResponse, ResponseFormat: sdktranslator.FormatOpenAIResponse,
		OriginalRequest: payload,
	})
	if err == nil {
		t.Fatal("Execute returned nil error for relay error message")
	}
	if got := clienterror.HTTPStatusFromError(err); got != http.StatusTooManyRequests {
		t.Fatalf("HTTPStatusFromError = %d, want %d (err=%v)", got, http.StatusTooManyRequests, err)
	}
	if errClient := <-clientDone; errClient != nil {
		t.Fatal(errClient)
	}
}

func TestAIStudioRelayErrorStatusStream(t *testing.T) {
	relay, authID, clientDone := startAIStudioRelayErrorClient(t, http.StatusTooManyRequests)
	executor := NewAIStudioExecutor(&config.Config{}, "aistudio", relay)
	auth := &cliproxyauth.Auth{ID: authID, Provider: "aistudio"}
	chunks := issue6258StartStream(t, t.Context(), executor, auth, `{"input":"hello","stream":true}`)
	var streamErr error
	for chunk := range chunks {
		if chunk.Err != nil && streamErr == nil {
			streamErr = chunk.Err
		}
	}
	if streamErr == nil {
		t.Fatal("stream returned no error chunk for relay error message")
	}
	if got := clienterror.HTTPStatusFromError(streamErr); got != http.StatusTooManyRequests {
		t.Fatalf("HTTPStatusFromError = %d, want %d (err=%v)", got, http.StatusTooManyRequests, streamErr)
	}
	if errClient := <-clientDone; errClient != nil {
		t.Fatal(errClient)
	}
}
