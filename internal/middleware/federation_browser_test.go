package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// Browsers post SAML messages from the IdP's or SP's page, so their Origin is another site.
func TestCORSAllowsOnlySAMLMessagesFromOtherSites(t *testing.T) {
	previous := viper.Get("CORS_ALLOWED_ORIGINS")
	viper.Set("CORS_ALLOWED_ORIGINS", "https://app.example.test")
	t.Cleanup(func() { viper.Set("CORS_ALLOWED_ORIGINS", previous) })
	router := gin.New()
	router.Use(CORSMiddleware())
	router.Any("/*any", func(c *gin.Context) { c.Status(http.StatusOK) })

	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/auth/sso/saml/provider/acs", http.StatusOK},
		{http.MethodPost, "/saml/idp/app/sso", http.StatusOK},
		{http.MethodPost, "/saml/idp/app/slo", http.StatusOK},
		{http.MethodPost, "/saml/idp/app/sso/complete", http.StatusForbidden},
		{http.MethodGet, "/saml/idp/app/sso", http.StatusForbidden},
		{http.MethodPost, "/auth/sso/exchange", http.StatusForbidden},
		{http.MethodPost, "/gui/sso/login/provider", http.StatusForbidden},
		{http.MethodPost, "/login", http.StatusForbidden},
	} {
		for _, origin := range []string{"https://idp.example.test", "null"} {
			request := httptest.NewRequest(tc.method, tc.path, nil)
			request.Header.Set("Origin", origin)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			if recorder.Code != tc.want {
				t.Errorf("%s %s from %s: status %d, want %d", tc.method, tc.path, origin, recorder.Code, tc.want)
			}
			if recorder.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Errorf("%s %s lets %s read the response", tc.method, tc.path, origin)
			}
		}
	}
}

func TestSecurityHeadersLetFederationPagesWork(t *testing.T) {
	policy := func(path string) string {
		return doSecurityRequest(path).Header().Get("Content-Security-Policy")
	}
	// The SAML login page runs inline script and ends in a form post to the SP.
	samlPolicy := policy("/saml/idp/app/login")
	if !strings.Contains(samlPolicy, "script-src 'self' 'unsafe-inline'") || strings.Contains(samlPolicy, "form-action") ||
		!strings.Contains(samlPolicy, "frame-ancestors 'none'") {
		t.Errorf("SAML login page policy = %q", samlPolicy)
	}
	// The branding logo is a public HTTPS image; other GUI pages keep the strict image policy.
	if got := policy("/gui/sso/login"); !strings.Contains(got, "img-src 'self' data: https:") || !strings.Contains(got, "form-action 'self'") {
		t.Errorf("SSO discovery page policy = %q", got)
	}
	if got := policy("/gui/my-account"); strings.Contains(got, "https:;") || !strings.Contains(got, "img-src 'self' data:;") {
		t.Errorf("GUI policy = %q", got)
	}
}
