package cliproxy

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
)

// primeRecordingExecutor answers every request and records which credential served it.
type primeRecordingExecutor struct {
	mu     sync.Mutex
	served []string
}

func (e *primeRecordingExecutor) Identifier() string { return "claude" }

func (e *primeRecordingExecutor) Execute(_ context.Context, auth *coreauth.Auth, _ cliproxyexecutor.Request, _ cliproxyexecutor.Options) (cliproxyexecutor.Response, error) {
	e.mu.Lock()
	e.served = append(e.served, auth.ID)
	e.mu.Unlock()
	return cliproxyexecutor.Response{Payload: []byte(`{}`)}, nil
}

func (e *primeRecordingExecutor) ExecuteStream(context.Context, *coreauth.Auth, cliproxyexecutor.Request, cliproxyexecutor.Options) (*cliproxyexecutor.StreamResult, error) {
	return nil, nil
}

func (e *primeRecordingExecutor) Refresh(_ context.Context, auth *coreauth.Auth) (*coreauth.Auth, error) {
	return auth, nil
}

func (e *primeRecordingExecutor) CountTokens(context.Context, *coreauth.Auth, cliproxyexecutor.Request, cliproxyexecutor.Options) (cliproxyexecutor.Response, error) {
	return cliproxyexecutor.Response{}, nil
}

func (e *primeRecordingExecutor) HttpRequest(context.Context, *coreauth.Auth, *http.Request) (*http.Response, error) {
	return nil, nil
}

// Session affinity with rebind-on: never must not bind every prime to the first
// credential primed: each credential's prime has to reach that credential.
func TestPrimeQuotaWindowReachesEveryCredentialUnderRebindNever(t *testing.T) {
	ctx := context.Background()
	manager := coreauth.NewManager(nil, nil, nil)
	manager.SetRetryConfig(0, 0, 0)
	affinity := coreauth.NewSessionAffinitySelectorWithConfig(coreauth.SessionAffinityConfig{
		Fallback: &coreauth.ResetFirstSelector{},
		TTL:      time.Hour,
		RebindOn: coreauth.SessionAffinityRebindOnNever,
	})
	defer affinity.Stop()
	manager.SetSelector(affinity)
	executor := &primeRecordingExecutor{}
	manager.RegisterExecutor(executor)

	ids := []string{"prime-test-a", "prime-test-b"}
	model := quotaPrimeRequests["claude"].model
	for _, id := range ids {
		if _, errRegister := manager.Register(coreauth.WithSkipPersist(ctx), &coreauth.Auth{ID: id, Provider: "claude", Status: coreauth.StatusActive}); errRegister != nil {
			t.Fatal(errRegister)
		}
		registry.GetGlobalRegistry().RegisterClient(id, "claude", []*registry.ModelInfo{{ID: model}})
		clientID := id
		t.Cleanup(func() { registry.GetGlobalRegistry().UnregisterClient(clientID) })
	}

	service := &Service{coreManager: manager}
	for _, id := range ids {
		auth, ok := manager.GetByID(id)
		if !ok {
			t.Fatalf("auth %s not registered", id)
		}
		if errPrime := service.primeQuotaWindow(ctx, auth); errPrime != nil {
			t.Fatalf("prime %s: %v", id, errPrime)
		}
	}

	executor.mu.Lock()
	defer executor.mu.Unlock()
	if len(executor.served) != len(ids) || executor.served[0] != ids[0] || executor.served[1] != ids[1] {
		t.Fatalf("served = %v, want %v", executor.served, ids)
	}
}
