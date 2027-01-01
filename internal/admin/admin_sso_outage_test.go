package admin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/internal/redis/redistest"
	"github.com/google/uuid"
)

func TestAdminSSOCallbacksFailClosedDuringOutage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redistest.Break(t)
	config := orgsso.NewService(orgsso.NewGormStore(nil), nil)
	handler := &GUIHandler{AdminSSOLogin: orgsso.NewAdminLoginService(config, orgsso.NewRedisStateStore())}
	state := orgsso.AdminSSOStatePrefix + orgsso.AdminSSOPurposeLogin + "_nonce"

	for name, callback := range map[string]func(c *gin.Context){
		"oidc": func(c *gin.Context) { handler.CompleteAdminOIDC(c, state, "code", state) },
		"saml": func(c *gin.Context) { handler.CompleteAdminSAML(c, uuid.New(), state, state) },
	} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, "/callback", nil)
			callback(c)
			if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" {
				t.Fatalf("status=%d retry-after=%q", recorder.Code, recorder.Header().Get("Retry-After"))
			}
			if cookie := recorder.Header().Get("Set-Cookie"); cookie != "" {
				t.Fatalf("outage changed cookies: %q", cookie)
			}
		})
	}
}

func TestValidateSessionReportsOutage(t *testing.T) {
	redistest.Break(t)
	if _, err := (&AccountService{}).ValidateSession("session"); !errors.Is(err, redis.ErrStateUnavailable) {
		t.Fatalf("err=%v, want ErrStateUnavailable", err)
	}
}
