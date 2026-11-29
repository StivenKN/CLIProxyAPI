package wsrelay

import (
	"net/http"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/clienterror"
)

func TestDecodeErrorExposesRelayStatus(t *testing.T) {
	err := decodeError(map[string]any{"error": "RESOURCE_EXHAUSTED", "status": float64(http.StatusTooManyRequests)})
	if got := clienterror.HTTPStatusFromError(err); got != http.StatusTooManyRequests {
		t.Fatalf("HTTPStatusFromError = %d, want %d (err=%v)", got, http.StatusTooManyRequests, err)
	}
	if got, want := err.Error(), "RESOURCE_EXHAUSTED (status=429)"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestDecodeErrorWithoutErrorStatusHasNoStatus(t *testing.T) {
	for _, payload := range []map[string]any{
		{"error": "boom"},
		{"error": "boom", "status": float64(http.StatusOK)},
		{"error": "boom", "status": float64(1000)},
	} {
		if got := clienterror.HTTPStatusFromError(decodeError(payload)); got != 0 {
			t.Fatalf("HTTPStatusFromError(%v) = %d, want 0", payload, got)
		}
	}
}
