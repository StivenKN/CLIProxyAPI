package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	proxyconfig "github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	sdkaccess "github.com/router-for-me/CLIProxyAPI/v8/sdk/access"
)

type rejectingAccessProvider struct{}

func (rejectingAccessProvider) Identifier() string { return "reject-all" }

func (rejectingAccessProvider) Authenticate(context.Context, *http.Request) (*sdkaccess.Result, *sdkaccess.AuthError) {
	return nil, sdkaccess.NewInvalidCredentialError()
}

// The access log line appends gin errors, so a rejected API key must record
// its reason there or the 401 shows up without one.
func TestAuthMiddlewareRecordsRejectionReasonForAccessLog(t *testing.T) {
	gin.SetMode(gin.TestMode)
	manager := sdkaccess.NewManager()
	manager.SetProviders([]sdkaccess.Provider{rejectingAccessProvider{}})

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	AuthMiddleware(manager, false)(c)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
	reason := c.Errors.ByType(gin.ErrorTypePrivate).String()
	if !strings.Contains(reason, sdkaccess.NewInvalidCredentialError().Message) {
		t.Fatalf("gin errors = %q, want the rejection reason", reason)
	}
}

// With no API keys configured, the client API stays open only when the server
// binds to loopback; a server reachable from other hosts must not serve keyless.
func TestClientAPIWithoutKeysRequiresLoopbackBind(t *testing.T) {
	for _, test := range []struct {
		host string
		want int
	}{
		{host: "", want: http.StatusUnauthorized},
		{host: "0.0.0.0", want: http.StatusUnauthorized},
		{host: "192.168.1.10", want: http.StatusUnauthorized},
		{host: "127.0.0.1", want: http.StatusOK},
		{host: "localhost", want: http.StatusOK},
		{host: "[::1]", want: http.StatusOK},
	} {
		t.Run(test.host, func(t *testing.T) {
			server := newTestServerWithConfig(t, &proxyconfig.Config{Host: test.host})
			recorder := httptest.NewRecorder()
			server.engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
			if recorder.Code != test.want {
				t.Fatalf("GET /v1/models status = %d, want %d (body %s)", recorder.Code, test.want, recorder.Body.String())
			}
		})
	}
}
