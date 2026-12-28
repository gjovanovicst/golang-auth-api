package orgsso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/social"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type oidcSecurityFixture struct {
	service  *Service
	login    *LoginService
	idp      *fakeLoginOIDCServer
	state    *memStateStore
	provider *models.OrganizationSSOProvider
	appID    uuid.UUID
	orgID    uuid.UUID
	userID   uuid.UUID
}

func newOIDCSecurityFixture(t *testing.T) *oidcSecurityFixture {
	t.Helper()
	setupLoginTestEnv()
	orgID := uuid.New()
	appID := uuid.New()
	providerID := uuid.New()
	userID := uuid.New()
	store := verifiedDomainStore(orgID)
	cipher := testCipher(t)
	enc, version, err := cipher.Encrypt("client-secret")
	if err != nil {
		t.Fatal(err)
	}
	idp := newFakeLoginOIDCServer(t)
	t.Cleanup(idp.server.Close)
	provider := &models.OrganizationSSOProvider{
		ID: providerID, OrganizationID: orgID, Kind: KindOIDC, Name: "Corp IdP",
		Enabled: true, JITEnabled: true,
		AllowedEmailDomains: encodeStrings([]string{"example.com"}),
		OIDCIssuer:          idp.server.URL,
		OIDCDiscoveryURL:    idp.server.URL + "/.well-known/openid-configuration",
		OIDCClientID:        "client-1",
		OIDCClientSecretEnc: enc, OIDCClientSecretKeyVer: version,
		OIDCScopes: encodeStrings([]string{"openid", "profile", "email"}), OIDCEmailClaim: "email",
	}
	store.providers[providerID] = provider
	config := NewService(store, cipher)
	config.PublicURL = "https://api.example.test"
	state := newMemStateStore()
	login := &LoginService{
		Config: config, Users: fakeUserDirectory{orgID: orgID}, State: state,
		ResolveIdentity: func(*models.OrganizationSSOProvider, uuid.UUID, string, string, map[string]interface{}) (uuid.UUID, error) {
			return userID, nil
		},
	}
	return &oidcSecurityFixture{
		service: config, login: login, idp: idp, state: state, provider: provider,
		appID: appID, orgID: orgID, userID: userID,
	}
}

func (f *oidcSecurityFixture) complete(t *testing.T, mutate func(*fakeLoginOIDCServer)) error {
	t.Helper()
	start, err := f.login.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback")
	if err != nil {
		return err
	}
	authURL, err := url.Parse(start.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	f.idp.expectedNonce = authURL.Query().Get("nonce")
	if mutate != nil {
		mutate(f.idp)
	}
	_, err = f.login.Complete(context.Background(), authURL.Query().Get("state"), "code-1", start.StateNonce)
	return err
}

func TestOIDCSecurityMatrixRejectsTampering(t *testing.T) {
	t.Run("tampered id token signature", func(t *testing.T) {
		f := newOIDCSecurityFixture(t)
		otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.complete(t, func(idp *fakeLoginOIDCServer) { idp.signKey = otherKey }); err == nil {
			t.Fatal("ID token signed by an untrusted key was accepted")
		}
	})
	t.Run("wrong audience", func(t *testing.T) {
		f := newOIDCSecurityFixture(t)
		if err := f.complete(t, func(idp *fakeLoginOIDCServer) { idp.audience = "other-client" }); err == nil {
			t.Fatal("ID token for another client was accepted")
		}
	})
	t.Run("wrong issuer", func(t *testing.T) {
		f := newOIDCSecurityFixture(t)
		if err := f.complete(t, func(idp *fakeLoginOIDCServer) { idp.issuerOverride = "https://evil.example" }); err == nil {
			t.Fatal("ID token from another issuer was accepted")
		}
	})
	t.Run("wrong nonce", func(t *testing.T) {
		f := newOIDCSecurityFixture(t)
		if err := f.complete(t, func(idp *fakeLoginOIDCServer) { idp.nonceOverride = "replayed-nonce" }); err == nil {
			t.Fatal("ID token with a wrong nonce was accepted")
		}
	})
}

func TestOIDCExpiredStateAndWrongOrganization(t *testing.T) {
	t.Run("expired state", func(t *testing.T) {
		f := newOIDCSecurityFixture(t)
		start, err := f.login.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback")
		if err != nil {
			t.Fatal(err)
		}
		authURL, _ := url.Parse(start.AuthorizationURL)
		f.state.expired = true
		if _, err := f.login.Complete(context.Background(), authURL.Query().Get("state"), "code-1", start.StateNonce); err == nil {
			t.Fatal("expired login state was accepted")
		}
	})
	t.Run("provider transaction tampered to another organization", func(t *testing.T) {
		f := newOIDCSecurityFixture(t)
		start, err := f.login.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback")
		if err != nil {
			t.Fatal(err)
		}
		authURL, _ := url.Parse(start.AuthorizationURL)
		var transaction LoginTransaction
		if err := json.Unmarshal([]byte(f.state.login[start.StateNonce]), &transaction); err != nil {
			t.Fatal(err)
		}
		transaction.OrganizationID = uuid.NewString()
		encoded, _ := json.Marshal(transaction)
		f.state.login[start.StateNonce] = string(encoded)
		if _, err := f.login.Complete(context.Background(), authURL.Query().Get("state"), "code-1", start.StateNonce); err == nil {
			t.Fatal("login transaction moved to another organization was accepted")
		}
	})
}

func TestOIDCProviderOutageFailsStart(t *testing.T) {
	f := newOIDCSecurityFixture(t)
	f.idp.server.Close()
	if _, err := f.login.Start(context.Background(), f.appID, f.provider.ID, "http://localhost:5173/callback"); err == nil {
		t.Fatal("SSO start succeeded while the provider discovery endpoint was down")
	}
}

// TestOIDCStateTokenTamperingStillCannotForgeAnotherApp exercises the signed state layer:
// a state token minted for another app must not match the stored transaction.
func TestOIDCStateTokenTamperingCannotForgeAnotherApp(t *testing.T) {
	f := newOIDCSecurityFixture(t)
	stateToken, _, err := social.NewOAuthState("http://localhost:5173/callback", uuid.NewString(), social.FlowLogin, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.login.Complete(context.Background(), stateToken, "code-1", "cookie"); err == nil {
		t.Fatal("unrelated state token was accepted")
	}
}
