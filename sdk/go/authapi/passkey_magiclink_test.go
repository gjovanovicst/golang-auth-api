package authapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestMagicLinkFlow(t *testing.T) {
	seen := map[string]map[string]any{}
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("%s %s unexpectedly sent Authorization", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-App-ID") != testAppID {
			t.Errorf("X-App-ID = %q", r.Header.Get("X-App-ID"))
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.Body != nil {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seen[r.URL.Path] = body
		}
		switch r.URL.Path {
		case "/magic-link/request":
			_, _ = w.Write([]byte(`{"message":"If an account exists with that email, a magic link has been sent."}`))
		case "/magic-link/verify":
			_, _ = w.Write([]byte(`{"access_token":"access-magic","refresh_token":"refresh-magic"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	if err := client.RequestMagicLink(context.Background(), "user@example.com"); err != nil {
		t.Fatalf("RequestMagicLink: %v", err)
	}
	if seen["/magic-link/request"]["email"] != "user@example.com" {
		t.Fatalf("request body = %#v", seen["/magic-link/request"])
	}
	if _, exists := seen["/magic-link/request"]["app_id"]; exists {
		t.Fatal("magic-link request must not send app_id")
	}

	tokens, err := client.VerifyMagicLink(context.Background(), "magic-token", "00000000-0000-0000-0000-000000000009")
	if err != nil {
		t.Fatalf("VerifyMagicLink: %v", err)
	}
	if tokens == nil || tokens.AccessToken != "access-magic" {
		t.Fatalf("tokens = %+v", tokens)
	}
	if seen["/magic-link/verify"]["token"] != "magic-token" ||
		seen["/magic-link/verify"]["app_id"] != "00000000-0000-0000-0000-000000000009" {
		t.Fatalf("verify body = %#v", seen["/magic-link/verify"])
	}
	stored, ok := client.Tokens()
	if !ok || stored.RefreshToken != "refresh-magic" {
		t.Fatalf("tokens were not stored: %+v ok=%v", stored, ok)
	}

	if _, err := client.VerifyMagicLink(context.Background(), "  "); err == nil {
		t.Fatal("empty magic-link token must fail before the request")
	}
}

func TestPasskeyManagement(t *testing.T) {
	seen := map[string]map[string]any{}
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Body != nil && (r.Method == http.MethodPut || r.Method == http.MethodPost) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seen[r.Method+" "+r.URL.Path] = body
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/passkeys":
			_, _ = w.Write([]byte(`{"passkeys":[{"id":"pk-1","name":"Laptop","created_at":"2026-01-01T00:00:00Z","backup_eligible":true,"backup_state":true,"transports":["internal"]}]}`))
		case r.Method == http.MethodPut && r.URL.Path == "/passkeys/pk-1":
			_, _ = w.Write([]byte(`{"message":"Passkey renamed successfully"}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/passkeys/pk-1":
			_, _ = w.Write([]byte(`{"message":"Passkey deleted successfully"}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	passkeys, err := client.Passkeys(context.Background())
	if err != nil {
		t.Fatalf("Passkeys: %v", err)
	}
	if len(passkeys) != 1 || passkeys[0].Name != "Laptop" || !passkeys[0].BackupEligible || len(passkeys[0].Transports) != 1 {
		t.Fatalf("passkeys = %+v", passkeys)
	}
	if err := client.RenamePasskey(context.Background(), "pk-1", "Work laptop"); err != nil {
		t.Fatalf("RenamePasskey: %v", err)
	}
	if seen["PUT /passkeys/pk-1"]["name"] != "Work laptop" {
		t.Fatalf("rename body = %#v", seen["PUT /passkeys/pk-1"])
	}
	if err := client.DeletePasskey(context.Background(), "pk-1"); err != nil {
		t.Fatalf("DeletePasskey: %v", err)
	}
	if err := client.RenamePasskey(context.Background(), "", "name"); err == nil {
		t.Fatal("empty passkey ID must fail before the request")
	}
	if err := client.RenamePasskey(context.Background(), "pk-1", ""); err == nil {
		t.Fatal("empty passkey name must fail before the request")
	}
	if err := client.DeletePasskey(context.Background(), " "); err == nil {
		t.Fatal("empty passkey ID must fail before the request")
	}
}
