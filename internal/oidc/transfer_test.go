package oidc

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func baseExport() ClientExport {
	return ClientExport{
		ClientID:          "client-123",
		Name:              "Web app",
		Description:       "Primary frontend",
		RedirectURIs:      []string{"https://app.example.com/callback", "https://app.example.com/silent"},
		AllowedGrantTypes: []string{"authorization_code", "refresh_token"},
		AllowedScopes:     []string{"openid", "profile", "email"},
		RequireConsent:    true,
		IsConfidential:    true,
		PKCERequired:      true,
		LogoURL:           "https://app.example.com/logo.png",
		LoginTheme:        "dark",
		LoginPrimaryColor: "#4f46e5",
		IsActive:          true,
	}
}

func TestClientRoundTripPreservesMetadata(t *testing.T) {
	appID := uuid.New()
	original := baseExport()

	model := clientFromExport(appID, original, original.ClientID, "hash-not-exported")
	exported, err := clientToExport(model)
	if err != nil {
		t.Fatalf("clientToExport: %v", err)
	}

	if exported.ClientID != original.ClientID || exported.Name != original.Name || exported.Description != original.Description {
		t.Fatalf("identity fields changed: %+v", exported)
	}
	if len(exported.RedirectURIs) != 2 || exported.RedirectURIs[0] != original.RedirectURIs[0] || exported.RedirectURIs[1] != original.RedirectURIs[1] {
		t.Fatalf("redirect URIs changed: %v", exported.RedirectURIs)
	}
	if strings.Join(exported.AllowedGrantTypes, ",") != strings.Join(original.AllowedGrantTypes, ",") {
		t.Fatalf("grant types changed: %v", exported.AllowedGrantTypes)
	}
	if strings.Join(exported.AllowedScopes, " ") != strings.Join(original.AllowedScopes, " ") {
		t.Fatalf("scopes changed: %v", exported.AllowedScopes)
	}
	if exported.RequireConsent != original.RequireConsent ||
		exported.IsConfidential != original.IsConfidential ||
		exported.PKCERequired != original.PKCERequired ||
		exported.IsActive != original.IsActive {
		t.Fatalf("boolean flags changed: %+v", exported)
	}
	if exported.LogoURL != original.LogoURL || exported.LoginTheme != original.LoginTheme || exported.LoginPrimaryColor != original.LoginPrimaryColor {
		t.Fatalf("presentation fields changed: %+v", exported)
	}
}

func TestBundleJSONContainsNoSecretMaterial(t *testing.T) {
	model := clientFromExport(uuid.New(), baseExport(), "client-123", "$2a$12$secret-hash-should-not-leak")
	exported, err := clientToExport(model)
	if err != nil {
		t.Fatalf("clientToExport: %v", err)
	}
	bundle := ClientBundle{
		Format:        ClientBundleFormat,
		Version:       ClientBundleVersion,
		ApplicationID: uuid.NewString(),
		ExportedAt:    time.Now().UTC(),
		Clients:       []ClientExport{exported},
	}
	raw, err := json.Marshal(bundle)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, forbidden := range []string{"secret-hash-should-not-leak", "client_secret", "client_secret_hash"} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("bundle JSON leaks %q: %s", forbidden, raw)
		}
	}
}

func TestValidateClientBundle(t *testing.T) {
	valid := func() *ClientBundle {
		return &ClientBundle{
			Format:  ClientBundleFormat,
			Version: ClientBundleVersion,
			Clients: []ClientExport{baseExport()},
		}
	}

	if err := ValidateClientBundle(valid()); err != nil {
		t.Fatalf("valid bundle rejected: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*ClientBundle)
	}{
		{name: "wrong format", mutate: func(b *ClientBundle) { b.Format = "other" }},
		{name: "wrong version", mutate: func(b *ClientBundle) { b.Version = 2 }},
		{name: "no clients", mutate: func(b *ClientBundle) { b.Clients = nil }},
		{name: "missing name", mutate: func(b *ClientBundle) { b.Clients[0].Name = "  " }},
		{name: "no redirect URIs", mutate: func(b *ClientBundle) { b.Clients[0].RedirectURIs = nil }},
		{name: "redirect URI scheme", mutate: func(b *ClientBundle) { b.Clients[0].RedirectURIs = []string{"javascript:alert(1)"} }},
		{name: "redirect URI malformed", mutate: func(b *ClientBundle) { b.Clients[0].RedirectURIs = []string{"https://exa mple.com/cb"} }},
		{name: "unsupported grant", mutate: func(b *ClientBundle) { b.Clients[0].AllowedGrantTypes = []string{"password"} }},
		{name: "no grants", mutate: func(b *ClientBundle) { b.Clients[0].AllowedGrantTypes = nil }},
		{name: "unsupported scope", mutate: func(b *ClientBundle) { b.Clients[0].AllowedScopes = []string{"openid", "admin"} }},
		{name: "no scopes", mutate: func(b *ClientBundle) { b.Clients[0].AllowedScopes = nil }},
		{name: "unsupported theme", mutate: func(b *ClientBundle) { b.Clients[0].LoginTheme = "neon" }},
		{name: "bad client id", mutate: func(b *ClientBundle) { b.Clients[0].ClientID = "has space" }},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			bundle := valid()
			testCase.mutate(bundle)
			if err := ValidateClientBundle(bundle); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}

	if err := ValidateClientBundle(nil); err == nil {
		t.Fatal("nil bundle must be rejected")
	}
}

func TestPlanImportReportsConflicts(t *testing.T) {
	first := baseExport()
	first.ClientID = "existing-client"
	second := baseExport()
	second.ClientID = "new-client"
	duplicate := baseExport()
	duplicate.ClientID = "new-client"
	generated := baseExport()
	generated.ClientID = ""

	creates, conflicts := planImport(
		[]ClientExport{first, second, duplicate, generated},
		map[string]bool{"existing-client": true},
	)

	if len(creates) != 2 {
		t.Fatalf("expected 2 creations (new-client, generated), got %d", len(creates))
	}
	if creates[0].ClientID != "new-client" || creates[1].ClientID != "" {
		t.Fatalf("unexpected creations: %+v", creates)
	}
	if len(conflicts) != 2 {
		t.Fatalf("expected 2 conflicts, got %+v", conflicts)
	}
	if conflicts[0].Reason != "client_id already exists" || conflicts[0].ClientID != "existing-client" {
		t.Fatalf("unexpected first conflict: %+v", conflicts[0])
	}
	if conflicts[1].Reason != "duplicate client_id in bundle" || conflicts[1].ClientID != "new-client" {
		t.Fatalf("unexpected second conflict: %+v", conflicts[1])
	}
}

func TestJWKSForRotation(t *testing.T) {
	appID := uuid.New()
	oldKey, err := GenerateRSAKey()
	if err != nil {
		t.Fatalf("generate old key: %v", err)
	}
	newKey, err := GenerateRSAKey()
	if err != nil {
		t.Fatalf("generate new key: %v", err)
	}
	previousPEM, err := PublicKeyToPEM(&oldKey.PublicKey)
	if err != nil {
		t.Fatalf("public PEM: %v", err)
	}
	retireAt := time.Now().Add(2 * time.Hour)

	app := &models.Application{
		ID:                      appID,
		OIDCCurrentKeyID:        KeyID(&newKey.PublicKey, ""),
		OIDCPreviousPublicKey:   previousPEM,
		OIDCPreviousKeyID:       appID.String(),
		OIDCPreviousKeyRetireAt: &retireAt,
	}

	now := time.Now()
	keys := JWKSFor(app, newKey, now)
	if len(keys) != 2 {
		t.Fatalf("before retirement expected 2 keys, got %d", len(keys))
	}
	if keys[0].Kid != app.OIDCCurrentKeyID {
		t.Fatalf("current kid: got %q, want %q", keys[0].Kid, app.OIDCCurrentKeyID)
	}
	if keys[1].Kid != appID.String() {
		t.Fatalf("previous kid must stay %q, got %q", appID, keys[1].Kid)
	}
	if keys[0].Kid == keys[1].Kid {
		t.Fatal("current and previous kids must differ")
	}

	after := JWKSFor(app, newKey, time.Now().Add(3*time.Hour))
	if len(after) != 1 || after[0].Kid != app.OIDCCurrentKeyID {
		t.Fatalf("after retirement expected only the current key, got %+v", after)
	}

	legacy := JWKSFor(&models.Application{ID: appID}, newKey, now)
	if len(legacy) != 1 || legacy[0].Kid != appID.String() {
		t.Fatalf("legacy app must publish its key under the app UUID, got %+v", legacy)
	}

	corrupt := &models.Application{ID: appID, OIDCPreviousPublicKey: "not-a-pem", OIDCPreviousKeyRetireAt: &retireAt}
	if keys := JWKSFor(corrupt, newKey, now); len(keys) != 1 {
		t.Fatalf("unreadable previous key must be skipped, got %d keys", len(keys))
	}

	if keys := JWKSFor(nil, newKey, now); keys != nil {
		t.Fatal("nil application must yield no keys")
	}
	if keys := JWKSFor(app, nil, now); keys != nil {
		t.Fatal("nil current key must yield no keys")
	}
}

func TestKeyIDStableAndDistinct(t *testing.T) {
	first, err := GenerateRSAKey()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	second, err := GenerateRSAKey()
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	firstID := KeyID(&first.PublicKey, "fallback")
	if firstID == "fallback" || firstID == "" {
		t.Fatalf("unexpected kid %q", firstID)
	}
	if again := KeyID(&first.PublicKey, "fallback"); again != firstID {
		t.Fatalf("kid is not stable: %q vs %q", firstID, again)
	}
	if other := KeyID(&second.PublicKey, "fallback"); other == firstID {
		t.Fatalf("different keys produced the same kid %q", other)
	}

	if got := CurrentKeyID(&models.Application{ID: uuid.New()}); strings.TrimSpace(got) == "" {
		t.Fatal("legacy application must fall back to its UUID")
	}
}

func TestSigningKeyRetireAfter(t *testing.T) {
	app := &models.Application{OIDCIDTokenTTL: 900}
	if got := signingKeyRetireAfter(app); got != 15*time.Minute {
		t.Fatalf("app TTL: got %v", got)
	}
	if got := signingKeyRetireAfter(&models.Application{}); got < time.Minute {
		t.Fatalf("fallback TTL too small: %v", got)
	}
}
