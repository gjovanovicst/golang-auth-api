package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
)

type testCSRFValidator struct {
	token string
}

func (v testCSRFValidator) ValidateSession(string) (*models.AdminAccount, error) {
	return &models.AdminAccount{}, nil
}
func (v testCSRFValidator) GenerateCSRFToken(string) (string, error) { return v.token, nil }
func (v testCSRFValidator) ValidateCSRFToken(_, token string) bool   { return token == v.token }

func TestCSRFMiddlewareProtectsAdminMembershipGUI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const token = "csrf-test-token"
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.GUISessionIDKey, "admin-session")
		c.Next()
	})
	router.Use(CSRFMiddleware(testCSRFValidator{token: token}))
	router.POST("/gui/admins", func(c *gin.Context) { c.Status(http.StatusOK) })

	makeRequest := func(headerToken, formToken string) *httptest.ResponseRecorder {
		body := strings.NewReader("_csrf=" + formToken)
		request := httptest.NewRequest(http.MethodPost, "/gui/admins", body)
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if headerToken != "" {
			request.Header.Set("X-CSRF-Token", headerToken)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}
	if recorder := makeRequest("", ""); recorder.Code != http.StatusForbidden {
		t.Fatalf("missing token status=%d, want 403", recorder.Code)
	}
	if recorder := makeRequest("wrong", ""); recorder.Code != http.StatusForbidden {
		t.Fatalf("invalid token status=%d, want 403", recorder.Code)
	}
	if recorder := makeRequest(token, ""); recorder.Code != http.StatusOK {
		t.Fatalf("valid header token status=%d, want 200", recorder.Code)
	}
	if recorder := makeRequest("", token); recorder.Code != http.StatusOK {
		t.Fatalf("valid form token status=%d, want 200", recorder.Code)
	}
}
