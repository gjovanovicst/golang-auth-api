package web

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEnterpriseSSOTemplates(t *testing.T) {
	now := time.Now()
	providerID := uuid.NewString()
	domains := renderTemplateForTest(t, "sso_domains", map[string]interface{}{
		"CSRFToken": "csrf",
		"Domains": []map[string]interface{}{
			{"ID": uuid.NewString(), "Domain": "example.com", "VerificationToken": "token-1", "VerifiedAt": nil},
			{"ID": uuid.NewString(), "Domain": "verified.example", "VerificationToken": "token-2", "VerifiedAt": &now},
		},
	})
	for _, want := range []string{"example.com", "_authapi-verify.example.com", "authapi-domain-verification=token-1", "hx-post=\"/gui/sso/domains\"", "hx-post=\"/gui/sso/domains/"} {
		if !strings.Contains(domains, want) {
			t.Fatalf("domain panel missing %q", want)
		}
	}

	providers := renderTemplateForTest(t, "sso_providers", map[string]interface{}{
		"CSRFToken": "csrf",
		"Providers": []map[string]interface{}{
			{
				"ID": providerID, "Kind": "oidc", "Name": "Corp Entra", "Enabled": true, "JITEnabled": true,
				"AllowedEmailDomains": []string{"example.com"}, "OIDCClientSecretStored": true,
				"OIDCIssuer": "https://idp.example.test", "OIDCRedirectURI": "https://api.example.test/auth/sso/oidc/callback",
				"OIDCScopes": []string{"openid", "email"},
			},
			{
				"ID": uuid.NewString(), "Kind": "saml", "Name": "Corp SAML", "Enabled": false,
				"AllowedEmailDomains": []string{"example.com"}, "SAMLMetadataStored": true,
				"SAMLIdPEntityID":      "https://idp.example.test/entity",
				"SAMLMetadataURL":      "https://api.example.test/auth/sso/saml/metadata/id",
				"SAMLACSURL":           "https://api.example.test/auth/sso/saml/id/acs",
				"SAMLCertificateCount": 1,
			},
		},
	})
	for _, want := range []string{"Corp Entra", "Corp SAML", "secret stored", "metadata stored", "hx-get=\"/gui/sso/providers/" + providerID + "/edit\"", "hx-post=\"/gui/sso/providers/" + providerID + "/test\"", "hx-delete=\"/gui/sso/providers/" + providerID + "\""} {
		if !strings.Contains(providers, want) {
			t.Fatalf("provider panel missing %q", want)
		}
	}

	policy := renderTemplateForTest(t, "sso_policy", map[string]interface{}{
		"CSRFToken": "csrf",
		"Apps": []struct {
			ID         uuid.UUID
			Name       string
			TenantName string
		}{{ID: uuid.New(), Name: "App One", TenantName: "Tenant One"}},
		"Policies": []map[string]interface{}{
			{"ID": uuid.NewString(), "AppID": "", "Scope": "Organization default", "Mode": "required"},
			{"ID": uuid.NewString(), "AppID": uuid.NewString(), "Scope": "Application: App One", "Mode": "optional"},
		},
	})
	for _, want := range []string{"Organization default", "Application: App One", "required", "optional", "hx-put=\"/gui/sso/policy\"", "Save policy"} {
		if !strings.Contains(policy, want) {
			t.Fatalf("policy panel missing %q", want)
		}
	}

	oidcForm := renderTemplateForTest(t, "sso_provider_oidc_form", map[string]interface{}{
		"CSRFToken": "csrf", "IsEdit": false, "AllowedDomains": "example.com", "Scopes": "openid, email",
		"Provider": map[string]interface{}{
			"ID": "", "Name": "", "Enabled": false, "JITEnabled": false, "OIDCRedirectURI": "https://api.example.test/auth/sso/oidc/callback",
		},
	})
	for _, want := range []string{"Add OIDC provider", "hx-post=\"/gui/sso/providers\"", "client_secret"} {
		if !strings.Contains(oidcForm, want) {
			t.Fatalf("OIDC create form missing %q", want)
		}
	}
	oidcEdit := renderTemplateForTest(t, "sso_provider_oidc_form", map[string]interface{}{
		"CSRFToken": "csrf", "IsEdit": true, "AllowedDomains": "example.com", "Scopes": "openid",
		"Provider": map[string]interface{}{
			"ID": providerID, "Name": "Corp", "Enabled": true, "OIDCClientSecretStored": true,
			"OIDCIssuer": "https://idp.example.test", "OIDCClientID": "client",
		},
	})
	if !strings.Contains(oidcEdit, "hx-put=\"/gui/sso/providers/"+providerID+"\"") || !strings.Contains(oidcEdit, "leave empty to keep") {
		t.Fatal("OIDC edit form should be an update keeping the stored secret")
	}

	samlForm := renderTemplateForTest(t, "sso_provider_saml_form", map[string]interface{}{
		"CSRFToken": "csrf", "IsEdit": true, "AllowedDomains": "example.com", "NameIDFormat": "email",
		"Provider": map[string]interface{}{
			"ID": providerID, "Name": "Corp SAML", "Enabled": true, "SAMLMetadataStored": true,
			"SAMLIdPEntityID": "https://idp.example.test/entity",
			"SAMLMetadataURL": "https://api.example.test/auth/sso/saml/metadata/id",
			"SAMLACSURL":      "https://api.example.test/auth/sso/saml/id/acs",
		},
	})
	for _, want := range []string{"hx-put=\"/gui/sso/providers/" + providerID + "/saml\"", "leave empty to keep existing", "SAMLMetadataURL"} {
		if want == "SAMLMetadataURL" {
			want = "https://api.example.test/auth/sso/saml/metadata/id"
		}
		if !strings.Contains(samlForm, want) {
			t.Fatalf("SAML edit form missing %q", want)
		}
	}

	branding := renderTemplateForTest(t, "sso_branding", map[string]interface{}{
		"CSRFToken": "csrf",
		"Branding": map[string]interface{}{
			"OrganizationName":     "Acme",
			"DisplayName":          "Acme SSO",
			"EffectiveDisplayName": "Acme SSO",
			"LogoURL":              "https://cdn.example.test/logo.png",
			"PrimaryColor":         "#4f46e5",
			"SecondaryColor":       "#0ea5e9",
			"HasBranding":          true,
		},
	})
	for _, want := range []string{
		"Acme SSO", "https://cdn.example.test/logo.png", "#4f46e5", "#0ea5e9",
		`hx-put="/gui/sso/branding"`, `hx-delete="/gui/sso/branding"`, "Save branding", "Effective display name",
	} {
		if !strings.Contains(branding, want) {
			t.Fatalf("branding panel missing %q", want)
		}
	}
}
