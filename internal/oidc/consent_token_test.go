package oidc

import (
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/google/uuid"
	"github.com/spf13/viper"
)

func TestConsentTokenBindsAuthenticatedUser(t *testing.T) {
	viper.Set("JWT_SECRET", "oidc-consent-token-test-secret-32-bytes")
	handler := &Handler{}
	appID := uuid.New()
	userID := uuid.New().String()
	req := dto.OIDCAuthorizeRequest{
		ClientID: "client-1", RedirectURI: "https://rp.example/cb",
		Scope: "openid email", State: "state-1", CodeChallenge: "challenge",
		CodeChallengeMethod: "S256",
	}

	token := handler.buildConsentToken(appID, req, userID)
	state, err := handler.parseConsentToken(token)
	if err != nil {
		t.Fatalf("parse bound token: %v", err)
	}
	if state.AppID != appID.String() {
		t.Fatalf("app binding lost: %q", state.AppID)
	}
	if state.UserID != userID {
		t.Fatalf("user binding lost: got %q want %q", state.UserID, userID)
	}
	if state.Request.ClientID != req.ClientID || state.Request.State != req.State {
		t.Fatalf("auth params lost: %+v", state.Request)
	}

	anonymous := handler.buildConsentToken(appID, req, "")
	state, err = handler.parseConsentToken(anonymous)
	if err != nil {
		t.Fatalf("parse anonymous token: %v", err)
	}
	if state.UserID != "" {
		t.Fatalf("anonymous login-page token must not carry a user binding, got %q", state.UserID)
	}

	// An attacker cannot smuggle a different user id into a signed token.
	tampered := strings.Replace(token, "_uid="+userID, "_uid="+uuid.NewString(), 1)
	if tampered == token {
		t.Fatal("test setup: user id was not present in token")
	}
	if _, err := handler.parseConsentToken(tampered); err == nil {
		t.Fatal("tampered consent token unexpectedly verified")
	}
}

func TestConsentUserIDNeverComesFromForm(t *testing.T) {
	victimID := uuid.NewString()
	anonymous := &oidcConsentState{}
	if _, err := consentUserID(anonymous, victimID); err == nil {
		t.Fatal("anonymous consent state must not accept a posted user_id")
	}
	bound := &oidcConsentState{UserID: victimID}
	got, err := consentUserID(bound, "")
	if err != nil || got != victimID {
		t.Fatalf("bound consent state: got %q err=%v", got, err)
	}
	if _, err := consentUserID(bound, uuid.NewString()); err == nil {
		t.Fatal("mismatched posted user_id must be rejected")
	}
}
