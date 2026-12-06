package gemini

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/api/handlers"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	sdkconfig "github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

type cancelAfterWritesRecorder struct {
	*httptest.ResponseRecorder
	mu     sync.Mutex
	writes int
	after  int
	cancel context.CancelFunc
}

func (w *cancelAfterWritesRecorder) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.writes++
	if w.writes == w.after {
		w.cancel() // the client goes away mid-stream
	}
	w.mu.Unlock()
	return w.ResponseRecorder.Write(p)
}

func TestInteractionsStreamClientDisconnectDoesNotLeakAdapterGoroutine(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		for i := 0; i < 5000; i++ {
			if _, err := fmt.Fprintf(w, "event: content.delta\ndata: {\"event_type\":\"content.delta\",\"delta\":{\"type\":\"text\",\"text\":\"tok%d\"}}\n\n", i); err != nil {
				return
			}
			fl.Flush()
		}
	}))
	defer server.Close()

	manager := coreauth.NewManager(nil, nil, nil)
	manager.RegisterExecutor(executor.NewGeminiInteractionsExecutor(&config.Config{RequestRetry: 1}))
	auth := &coreauth.Auth{
		ID: "interactions-leak-auth", Provider: "gemini-interactions", Status: coreauth.StatusActive,
		Attributes: map[string]string{"api_key": "test-key", "base_url": server.URL},
		Metadata:   map[string]any{"email": "leak@example.com"},
	}
	if _, err := manager.Register(context.Background(), auth); err != nil {
		t.Fatal(err)
	}
	registry.GetGlobalRegistry().RegisterClient(auth.ID, auth.Provider, []*registry.ModelInfo{{ID: interactionsAgentAuthSelectionModel}})
	t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(auth.ID) })
	h := NewGeminiAPIHandler(handlers.NewBaseAPIHandlers(&sdkconfig.SDKConfig{}, manager))

	// The leak needs the adapter to hold a chunk at the moment the client leaves,
	// so it shows only with more than one CPU (31 of 200 runs on base with 4+).
	const runs = 200
	for i := 0; i < runs; i++ {
		reqCtx, cancel := context.WithCancel(context.Background())
		rec := &cancelAfterWritesRecorder{ResponseRecorder: httptest.NewRecorder(), after: 20, cancel: cancel}
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/v1beta/interactions", strings.NewReader(`{"agent":"agents/test-agent","input":"hi","stream":true}`)).WithContext(reqCtx)
		h.Interactions(ctx)
		cancel()
		if i == 0 && rec.writes < 20 {
			t.Fatalf("stream never reached the disconnect point: writes=%d body=%q", rec.writes, rec.Body.String())
		}
	}
	// The adapter goroutine must exit once the handler returns. Poll rather than
	// sleep a fixed time: a leaked goroutine stays blocked forever.
	leakedAdapters := func() (int, string) {
		buf := make([]byte, 64<<20)
		buf = buf[:runtime.Stack(buf, true)]
		leaked, sample := 0, ""
		for _, g := range strings.Split(string(buf), "\n\n") {
			if strings.Contains(g, "handleInteractionsStream.func") && strings.Contains(g, "chan send") {
				leaked++
				sample = g
			}
		}
		return leaked, sample
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		leaked, sample := leakedAdapters()
		if leaked == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d of %d disconnected streams left the adapter goroutine blocked on its channel send:\n%s", leaked, runs, sample)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
