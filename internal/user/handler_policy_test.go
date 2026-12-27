package user

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type fakeSSOPolicyChecker struct {
	required bool
	err      error
	called   bool
}

func (f *fakeSSOPolicyChecker) SSORequiredForEmail(_ context.Context, _ uuid.UUID, _ string) (bool, error) {
	f.called = true
	return f.required, f.err
}

func TestLoginBlocksPasswordWhenSSORequired(t *testing.T) {
	gin.SetMode(gin.TestMode)
	checker := &fakeSSOPolicyChecker{required: true}
	handler := &Handler{SSOPolicy: checker}
	router := gin.New()
	router.POST("/login", func(c *gin.Context) {
		c.Set("app_id", uuid.New())
		handler.Login(c)
	})
	request := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader(`{"email":"alice@example.com","password":"secret"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403: %s", recorder.Code, recorder.Body.String())
	}
	if !checker.called {
		t.Fatal("SSO policy checker was not called")
	}
	if !strings.Contains(recorder.Body.String(), "SSO is required") {
		t.Fatalf("unexpected body: %s", recorder.Body.String())
	}
}

func TestLoginFailsClosedWhenSSOPolicyErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := &Handler{SSOPolicy: &fakeSSOPolicyChecker{err: errors.New("db unavailable")}}
	router := gin.New()
	router.POST("/login", func(c *gin.Context) {
		c.Set("app_id", uuid.New())
		handler.Login(c)
	})
	request := httptest.NewRequest(http.MethodPost, "/login",
		strings.NewReader(`{"email":"alice@example.com","password":"secret"}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want 500: %s", recorder.Code, recorder.Body.String())
	}
}
