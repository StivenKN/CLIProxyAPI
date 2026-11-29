package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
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
	AuthMiddleware(manager)(c)

	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", recorder.Code)
	}
	reason := c.Errors.ByType(gin.ErrorTypePrivate).String()
	if !strings.Contains(reason, sdkaccess.NewInvalidCredentialError().Message) {
		t.Fatalf("gin errors = %q, want the rejection reason", reason)
	}
}
