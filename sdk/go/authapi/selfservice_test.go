package authapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func authenticatedTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	client, _ := newTestClient(t, handler)
	client.SetTokens(Tokens{AccessToken: "access-1", RefreshToken: "refresh-1"})
	return client
}

func TestProfileWritesAndSocialAccounts(t *testing.T) {
	seen := map[string]map[string]any{}
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		if r.Body != nil && (r.Method == http.MethodPut || r.Method == http.MethodPost || r.Method == http.MethodDelete) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			seen[r.Method+" "+r.URL.Path] = body
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/profile":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         "user-1",
				"email":      "user@example.com",
				"name":       "New Name",
				"created_at": "2026-01-01T00:00:00Z",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/profile/social-accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"social_accounts": []map[string]string{
					{"id": "social-1", "provider": "google", "provider_user_id": "g-1"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "ok"})
		}
	})

	user, err := client.UpdateProfile(context.Background(), ProfileUpdate{Name: "New Name", Locale: "en-US"})
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if user.Name != "New Name" || user.CreatedAt == "" {
		t.Fatalf("unexpected profile: %+v", user)
	}
	if seen["PUT /profile"]["name"] != "New Name" || seen["PUT /profile"]["locale"] != "en-US" {
		t.Fatalf("profile body = %#v", seen["PUT /profile"])
	}

	if err := client.UpdateEmail(context.Background(), "new@example.com", "old-password"); err != nil {
		t.Fatalf("UpdateEmail: %v", err)
	}
	if seen["PUT /profile/email"]["email"] != "new@example.com" || seen["PUT /profile/email"]["password"] != "old-password" {
		t.Fatalf("email body = %#v", seen["PUT /profile/email"])
	}

	if err := client.UpdatePassword(context.Background(), "old-password", "new-password"); err != nil {
		t.Fatalf("UpdatePassword: %v", err)
	}
	if seen["PUT /profile/password"]["current_password"] != "old-password" || seen["PUT /profile/password"]["new_password"] != "new-password" {
		t.Fatalf("password body = %#v", seen["PUT /profile/password"])
	}

	if err := client.SetPassword(context.Background(), "initial-password"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	if seen["POST /profile/set-password"]["new_password"] != "initial-password" {
		t.Fatalf("set-password body = %#v", seen["POST /profile/set-password"])
	}

	accounts, err := client.SocialAccounts(context.Background())
	if err != nil {
		t.Fatalf("SocialAccounts: %v", err)
	}
	if len(accounts) != 1 || accounts[0].ID != "social-1" || accounts[0].Provider != "google" {
		t.Fatalf("unexpected social accounts: %+v", accounts)
	}
	if err := client.UnlinkSocialAccount(context.Background(), "social-1"); err != nil {
		t.Fatalf("UnlinkSocialAccount: %v", err)
	}
	if err := client.UnlinkSocialAccount(context.Background(), ""); err == nil {
		t.Fatal("empty social account ID must fail")
	}
}

func TestDeleteAccountConfirmsAndClearsTokens(t *testing.T) {
	var body map[string]any
	var method, path string
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "deleted"})
	})

	if err := client.DeleteAccount(context.Background(), "current-password"); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if method != http.MethodDelete || path != "/profile" {
		t.Fatalf("request = %s %s", method, path)
	}
	if body["password"] != "current-password" || body["confirm_deletion"] != true {
		t.Fatalf("delete body = %#v", body)
	}
	if _, ok := client.Tokens(); ok {
		t.Fatal("tokens must be cleared after account deletion")
	}
}

func TestSessionsListRevokeOneAndAll(t *testing.T) {
	var revoked []string
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sessions": []map[string]any{
					{"id": "sess-1", "ip_address": "203.0.113.1", "is_current": true},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/sessions/sess-1":
			revoked = append(revoked, "sess-1")
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "ok"})
		case r.Method == http.MethodDelete && r.URL.Path == "/sessions":
			revoked = append(revoked, "all")
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "ok"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	sessions, err := client.Sessions(context.Background())
	if err != nil {
		t.Fatalf("Sessions: %v", err)
	}
	if len(sessions) != 1 || !sessions[0].IsCurrent || sessions[0].ID != "sess-1" {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}
	if err := client.RevokeSession(context.Background(), "sess-1"); err != nil {
		t.Fatalf("RevokeSession: %v", err)
	}
	if err := client.RevokeAllSessions(context.Background()); err != nil {
		t.Fatalf("RevokeAllSessions: %v", err)
	}
	if len(revoked) != 2 || revoked[0] != "sess-1" || revoked[1] != "all" {
		t.Fatalf("revocations = %#v", revoked)
	}
	if err := client.RevokeSession(context.Background(), ""); err == nil {
		t.Fatal("empty session ID must fail")
	}
}
