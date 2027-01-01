package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestContinueTo(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for target, allowed := range map[string]bool{
		"/gui/my-account?sso_link=linked":         true,
		"https://idp.example.test/sso?a=1&b=%22x": true,
		"//evil.example.test":                     false,
		"/\\evil.example.test":                    false,
		"javascript:alert(1)":                     false,
		"data:text/html,x":                        false,
		"":                                        false,
	} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		ContinueTo(c, target)
		if allowed != (recorder.Code == http.StatusOK) {
			t.Errorf("%q: status %d, allowed=%v", target, recorder.Code, allowed)
		}
		if !allowed && target != "" && strings.Contains(recorder.Body.String(), target) {
			t.Errorf("%q: refused target is in the page", target)
		}
		if allowed && (recorder.Header().Get("Location") != "" || strings.Contains(recorder.Body.String(), "<script")) {
			t.Errorf("%q: the page must work without a redirect or script", target)
		}
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	ContinueTo(c, `/gui/"><script>alert(1)</script>`)
	if strings.Contains(recorder.Body.String(), "<script") {
		t.Fatalf("target is not escaped: %s", recorder.Body.String())
	}
}
