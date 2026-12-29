package webhook

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestValidateWebhookURLRejectsInternalAndUnsafeTargets(t *testing.T) {
	blocked := []string{
		"http://127.0.0.1:8080/hook",
		"http://[::1]:8080/hook",
		"http://[::ffff:127.0.0.1]:8080/hook",
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/hook",
		"http://172.16.0.1/hook",
		"http://192.168.1.1/hook",
		"http://100.64.0.1/hook",
		"http://0.0.0.0/hook",
		"http://0.1.2.3/hook",
		"http://255.255.255.255/hook",
		"http://localhost/hook",
		"http://sub.localhost/hook",
		"https://user:pass@example.com/hook",
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/",
	}
	for _, raw := range blocked {
		if err := validateWebhookURL(raw); err == nil {
			t.Errorf("expected validateWebhookURL(%q) to fail", raw)
		}
	}
	if err := validateWebhookURL("https://example.com/webhooks/auth"); err != nil {
		t.Errorf("expected public https URL to pass, got %v", err)
	}
}

func TestValidateWebhookURLAllowlistRequiresExactHostAndPort(t *testing.T) {
	t.Setenv("WEBHOOK_ALLOW_PRIVATE_HOSTS", "127.0.0.1:8080,internal.example")
	if err := validateWebhookURL("http://127.0.0.1:8080/hook"); err != nil {
		t.Fatalf("allowlisted host:port should pass: %v", err)
	}
	if err := validateWebhookURL("http://127.0.0.1:8081/hook"); err == nil {
		t.Fatal("allowlist port must match exactly")
	}
	if err := validateWebhookURL("http://localhost:8080/hook"); err == nil {
		t.Fatal("unlisted loopback host must remain blocked")
	}
	if err := validateWebhookURL("http://internal.example:8080/hook"); err != nil {
		t.Fatalf("internal hostname should pass registration validation: %v", err)
	}
}

func TestWebhookHTTPClientBlocksLoopbackAndRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("internal-canary"))
	}))
	defer target.Close()

	client := newWebhookHTTPClient(2 * time.Second)
	if _, err := client.Get(target.URL); err == nil {
		t.Fatalf("expected webhook client to block loopback server %s", target.URL)
	}

	var redirectTargetHits atomic.Int32
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectTargetHits.Add(1)
		http.Error(w, "should not be requested", http.StatusInternalServerError)
	}))
	defer redirectTarget.Close()
	var redirectHits atomic.Int32
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectHits.Add(1)
		http.Redirect(w, r, redirectTarget.URL+"/latest/meta-data/", http.StatusFound)
	}))
	defer redirector.Close()
	t.Setenv("WEBHOOK_ALLOW_PRIVATE_HOSTS", redirector.URL[len("http://"):]+","+redirectTarget.URL[len("http://"):])
	if _, err := newWebhookHTTPClient(2 * time.Second).Get(redirector.URL); err == nil {
		t.Fatal("expected webhook redirect to be refused")
	}
	if redirectHits.Load() == 0 {
		t.Fatal("test did not reach the redirector")
	}
	if redirectTargetHits.Load() != 0 {
		t.Fatal("redirect target was requested")
	}
}

func TestRegisterEndpointRejectsUnsafeURLBeforeCrypto(t *testing.T) {
	svc := &Service{}
	if _, _, err := svc.RegisterEndpoint(uuid.New(), "user.registered", "http://169.254.169.254/latest/meta-data/", DefaultRetryPolicy()); err == nil {
		t.Fatal("unsafe URL must be rejected before endpoint creation")
	}
}
