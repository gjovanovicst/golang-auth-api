package authapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSSOProviders(t *testing.T) {
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/auth/sso/"+testAppID+"/providers" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if r.Header.Get("X-App-ID") != testAppID {
			t.Errorf("X-App-ID = %q", r.Header.Get("X-App-ID"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"providers": []map[string]string{
				{"id": "provider-1", "name": "Acme OIDC", "kind": "oidc"},
			},
			"sso_required": true,
		})
	})

	list, err := client.SSOProviders(context.Background())
	if err != nil {
		t.Fatalf("SSOProviders: %v", err)
	}
	if !list.SSORequired || len(list.Providers) != 1 {
		t.Fatalf("unexpected provider list: %+v", list)
	}
	if list.Providers[0].ID != "provider-1" || list.Providers[0].Name != "Acme OIDC" || list.Providers[0].Kind != "oidc" {
		t.Fatalf("unexpected provider: %+v", list.Providers[0])
	}
}

func TestSSOStartURL(t *testing.T) {
	client, server := newTestClient(t, func(http.ResponseWriter, *http.Request) {
		t.Fatal("SSOStartURL must not make an HTTP request")
	})

	got, err := client.SSOStartURL("provider-1", "https://app.example.com/callback")
	if err != nil {
		t.Fatalf("SSOStartURL: %v", err)
	}
	wantPath := "/auth/sso/" + testAppID + "/provider-1/start"
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse start URL: %v", err)
	}
	if parsed.Scheme+"://"+parsed.Host != server.URL || parsed.Path != wantPath {
		t.Fatalf("start URL = %q", got)
	}
	if parsed.Query().Get("redirect_uri") != "https://app.example.com/callback" {
		t.Fatalf("redirect_uri = %q", parsed.Query().Get("redirect_uri"))
	}
	if _, err := client.SSOStartURL("", ""); err == nil {
		t.Fatal("empty provider ID must fail")
	}
}

func TestExchangeSSOStoresTokens(t *testing.T) {
	var seenCode string
	var seenAppID string
	var seenCookie string
	client, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/auth/sso/exchange" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		seenAppID = r.Header.Get("X-App-ID")
		seenCookie = r.Header.Get("Cookie")
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		seenCode = body["code"]
		_ = json.NewEncoder(w).Encode(map[string]string{
			"access_token":  fakeJWT(time.Now().Add(time.Hour)),
			"refresh_token": "refresh-sso",
		})
	})

	tokens, err := client.ExchangeSSO(context.Background(), "sso-code-1")
	if err != nil {
		t.Fatalf("ExchangeSSO: %v", err)
	}
	if seenCode != "sso-code-1" || seenAppID != testAppID || seenCookie != "" {
		t.Fatalf("unexpected request: code=%q appID=%q cookie=%q", seenCode, seenAppID, seenCookie)
	}
	if tokens.RefreshToken != "refresh-sso" || tokens.AccessToken == "" {
		t.Fatalf("unexpected tokens: %+v", tokens)
	}
	stored, ok := client.Tokens()
	if !ok || stored.RefreshToken != "refresh-sso" {
		t.Fatalf("tokens were not stored: %+v ok=%v", stored, ok)
	}

	if _, err := client.ExchangeSSOWithCookie(context.Background(), "sso-code-2", "org_sso_state_nonce=nonce-1"); err != nil {
		t.Fatalf("ExchangeSSOWithCookie: %v", err)
	}
	if seenCode != "sso-code-2" || seenCookie != "org_sso_state_nonce=nonce-1" {
		t.Fatalf("explicit cookie was not forwarded: code=%q cookie=%q", seenCode, seenCookie)
	}
	if _, err := client.ExchangeSSO(context.Background(), ""); err == nil {
		t.Fatal("empty code must fail")
	}
}

func TestSSOStartURLHasNoSecret(t *testing.T) {
	client, _ := newTestClient(t, func(http.ResponseWriter, *http.Request) {})
	start, _ := client.SSOStartURL("provider-1", "https://app.example.com/callback")
	if strings.Contains(start, "client_secret") || strings.Contains(start, "access_token") {
		t.Fatalf("start URL leaked secret material: %s", start)
	}
}
