package management

import (
	"net/http"
	"sync"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"golang.org/x/crypto/bcrypt"
)

func newBcryptKeyHandler(t *testing.T, secret string) *Handler {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(secret), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}
	cfg := &config.Config{}
	cfg.RemoteManagement.AllowRemote = true
	cfg.RemoteManagement.SecretKey = string(hash)
	return &Handler{cfg: cfg, failedAttempts: make(map[string]*attemptInfo)}
}

// Parallel wrong guesses must not get past the ban before it lands: only
// maxFailures (5) of them may reach a key comparison.
func TestAuthenticateManagementKey_ParallelGuessesStopAtLimit(t *testing.T) {
	h := newBcryptKeyHandler(t, "right-key")

	const guesses = 200
	var wg sync.WaitGroup
	var mu sync.Mutex
	statuses := map[int]int{}
	start := make(chan struct{})
	for i := 0; i < guesses; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, status, _ := h.AuthenticateManagementKey("100.64.0.9", false, "wrong-guess")
			mu.Lock()
			statuses[status]++
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()

	if statuses[http.StatusUnauthorized] != 5 || statuses[http.StatusForbidden] != guesses-5 {
		t.Fatalf("got %d compared (401) and %d banned (403), want 5 and %d; all statuses: %v",
			statuses[http.StatusUnauthorized], statuses[http.StatusForbidden], guesses-5, statuses)
	}
	if ai := h.failedAttempts["100.64.0.9"]; ai == nil || ai.pending != 0 {
		t.Fatalf("guesses still held after all requests finished: %+v", ai)
	}
}

// The management panel sends many requests at once with the correct key; the
// guess limit must not turn any of them away.
func TestAuthenticateManagementKey_ParallelCorrectKeyAllAllowed(t *testing.T) {
	h := newBcryptKeyHandler(t, "right-key")

	const requests = 30
	var wg sync.WaitGroup
	errs := make(chan string, requests)
	start := make(chan struct{})
	for i := 0; i < requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if allowed, _, msg := h.AuthenticateManagementKey("100.64.0.9", false, "right-key"); !allowed {
				errs <- msg
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Fatalf("correct key was refused: %s", msg)
	}
	if ai := h.failedAttempts["100.64.0.9"]; ai == nil || ai.pending != 0 {
		t.Fatalf("guesses still held after all requests finished: %+v", ai)
	}
}
