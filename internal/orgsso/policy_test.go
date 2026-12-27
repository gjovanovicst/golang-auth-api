package orgsso

import (
	"context"
	"testing"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func TestSSOPolicyEnforcementAndLockoutGuards(t *testing.T) {
	ctx := context.Background()
	org := uuid.New()
	app := uuid.New()
	otherApp := uuid.New()
	store := verifiedDomainStore(org)
	store.appOrgs[app] = org
	store.appOrgs[otherApp] = org
	service := NewService(store, testCipher(t))

	// Required cannot be set without an enabled provider.
	if _, err := service.SetPolicy(org, nil, PolicyRequired); err == nil {
		t.Fatal("required policy accepted without an enabled provider")
	}
	provider := &models.OrganizationSSOProvider{
		ID: uuid.New(), OrganizationID: org, Kind: KindOIDC, Name: "Corp IdP", Enabled: true,
		AllowedEmailDomains: encodeStrings([]string{"example.com"}),
	}
	if err := store.CreateProvider(provider); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetPolicy(org, nil, "invalid"); err == nil {
		t.Fatal("invalid policy mode accepted")
	}
	if _, err := service.SetPolicy(org, &otherApp, PolicyRequired); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetPolicy(org, &app, PolicyRequired); err != nil {
		t.Fatal(err)
	}
	// The org default is required, but the app override below can make it optional.
	if _, err := service.SetPolicy(org, nil, PolicyRequired); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetPolicy(org, &app, PolicyOptional); err != nil {
		t.Fatal(err)
	}
	required, err := service.SSORequiredForEmail(ctx, app, "alice@example.com")
	if err != nil || required {
		t.Fatalf("app optional override: required=%v err=%v", required, err)
	}
	if _, err := service.SetPolicy(org, &app, PolicyRequired); err != nil {
		t.Fatal(err)
	}
	if required, err := service.SSORequiredForEmail(ctx, app, "alice@example.com"); err != nil || !required {
		t.Fatalf("required policy for verified domain: required=%v err=%v", required, err)
	}
	if required, err := service.SSORequiredForEmail(ctx, app, "alice@other.example"); err != nil || required {
		t.Fatalf("unverified domain was blocked: required=%v err=%v", required, err)
	}
	if required, err := service.SSORequiredForApp(app); err != nil || !required {
		t.Fatalf("SSORequiredForApp=%v err=%v", required, err)
	}
	// A provider that does not accept the email domain must not strand the user.
	provider.AllowedEmailDomains = encodeStrings([]string{"other.example"})
	if required, err := service.SSORequiredForEmail(ctx, app, "alice@example.com"); err != nil || required {
		t.Fatalf("provider without domain match still blocked local login: required=%v err=%v", required, err)
	}
	provider.Enabled = false
	if required, err := service.SSORequiredForApp(app); err != nil || required {
		t.Fatalf("inactive policy reported required: %v err=%v", required, err)
	}
	unknownApp := uuid.New()
	if _, err := service.SetPolicy(org, &unknownApp, PolicyOptional); err == nil {
		t.Fatal("policy accepted for an application outside the organisation")
	}

	// Required also cannot be set before domain ownership is proven.
	noDomainStore := newMemStore()
	noDomainApp := uuid.New()
	noDomainStore.appOrgs[noDomainApp] = org
	noDomainStore.providers[provider.ID] = &models.OrganizationSSOProvider{
		ID: provider.ID, OrganizationID: org, Kind: KindOIDC, Name: "Corp IdP", Enabled: true,
	}
	noDomainService := NewService(noDomainStore, testCipher(t))
	if _, err := noDomainService.SetPolicy(org, nil, PolicyRequired); err == nil {
		t.Fatal("required policy accepted without a verified domain")
	}
}
