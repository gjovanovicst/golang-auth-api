package outbound

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestPolicyRequireHTTPS(t *testing.T) {
	t.Setenv("TEST_ALLOW_HOSTS", "scim.internal, 127.0.0.1:8080")
	policy := Policy{Name: "test", AllowHostsEnv: "TEST_ALLOW_HOSTS", RequireHTTPS: true}
	for raw, ok := range map[string]bool{
		"https://scim.example.com/v2":   true,
		"http://scim.example.com/v2":    false,
		"http://scim.internal/v2":       true,
		"http://127.0.0.1:8080/v2":      true,
		"https://127.0.0.1:8081/v2":     false,
		"https://10.0.0.1/v2":           false,
		"https://[::1]/v2":              false,
		"https://LOCALHOST./v2":         false,
		"https://169.254.169.254/":      false,
		"https://user@scim.example.com": false,
		"ftp://scim.internal/v2":        false,
	} {
		if err := policy.ValidateURL(raw); (err == nil) != ok {
			t.Errorf("ValidateURL(%q)=%v, want ok=%v", raw, err, ok)
		}
	}
}

func TestPolicyAllowlistsAreSeparate(t *testing.T) {
	t.Setenv("TEST_ALLOW_A", "127.0.0.1")
	if err := (Policy{Name: "b", AllowHostsEnv: "TEST_ALLOW_B"}).ValidateURL("http://127.0.0.1/"); err == nil {
		t.Fatal("an entry in one allowlist must not open another")
	}
	if err := (Policy{Name: "none"}).ValidateURL("http://127.0.0.1/"); err == nil {
		t.Fatal("a policy without an allowlist must block private addresses")
	}
}

func TestPolicyClientChecksResolvedAddress(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer server.Close()
	_, err := Policy{Name: "test"}.Client(2 * time.Second).Get(server.URL)
	if !errors.Is(err, ErrAddressNotAllowed) || hits.Load() != 0 {
		t.Fatalf("err=%v hits=%d", err, hits.Load())
	}
}
