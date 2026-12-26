package util

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func clientIPForTest(t *testing.T, trustedProxies []string, remoteAddr, forwardedFor string) string {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	if err := router.SetTrustedProxies(trustedProxies); err != nil {
		t.Fatalf("set trusted proxies: %v", err)
	}
	var got string
	router.GET("/ip", func(c *gin.Context) {
		got = GetClientIP(c)
		c.Status(http.StatusOK)
	})
	request := httptest.NewRequest(http.MethodGet, "/ip", nil)
	request.RemoteAddr = remoteAddr
	if forwardedFor != "" {
		request.Header.Set("X-Forwarded-For", forwardedFor)
		request.Header.Set("X-Real-IP", forwardedFor)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return got
}

func TestGetClientIPIgnoresSpoofedForwardedHeadersByDefault(t *testing.T) {
	got := clientIPForTest(t, nil, "203.0.113.10:1234", "10.9.0.5")
	if got != "203.0.113.10" {
		t.Fatalf("spoofed X-Forwarded-For was trusted: got %q want 203.0.113.10", got)
	}
}

func TestGetClientIPUsesForwardedHeaderFromTrustedProxy(t *testing.T) {
	got := clientIPForTest(t, []string{"10.0.0.1"}, "10.0.0.1:1234", "203.0.113.10")
	if got != "203.0.113.10" {
		t.Fatalf("trusted proxy client IP not resolved: got %q want 203.0.113.10", got)
	}
}

func TestGetClientIPIgnoresForwardedHeaderFromUntrustedProxy(t *testing.T) {
	got := clientIPForTest(t, []string{"10.0.0.1"}, "198.51.100.7:1234", "10.9.0.5")
	if got != "198.51.100.7" {
		t.Fatalf("header from untrusted peer was trusted: got %q want 198.51.100.7", got)
	}
}
