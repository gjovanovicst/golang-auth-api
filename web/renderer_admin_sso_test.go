package web

import (
	"strings"
	"testing"
)

func TestAdminSSOTemplates(t *testing.T) {
	login := renderTemplateForTest(t, "admin_sso_login", map[string]interface{}{
		"Theme":    "light",
		"Email":    "alice@example.com",
		"Redirect": "/gui/applications",
		"Error":    "No organization SSO providers are available for that email address.",
		"Providers": []map[string]interface{}{
			{"ID": "provider-1", "Name": "Corp IdP", "Kind": "oidc"},
		},
	})
	for _, want := range []string{
		"Organization SSO",
		`action="/gui/sso/login"`,
		`action="/gui/sso/login/provider-1"`,
		`name="email"`,
		`value="alice@example.com"`,
		`name="redirect" value="/gui/applications"`,
		"No organization SSO providers are available",
		"Corp IdP",
		`/gui/login?redirect=%2Fgui%2Fapplications`,
	} {
		if !strings.Contains(login, want) {
			t.Fatalf("admin SSO login page is missing %q", want)
		}
	}

	brandedLogin := renderTemplateForTest(t, "admin_sso_login", map[string]interface{}{
		"Theme":    "light",
		"Email":    "",
		"Redirect": "/gui/",
		"Error":    "",
		"Providers": []map[string]interface{}{
			{"ID": "provider-1", "Name": "Corp IdP", "Kind": "oidc"},
		},
		"Branding": map[string]interface{}{
			"DisplayName":    "Acme <script>alert(1)</script>",
			"LogoURL":        "https://cdn.example.test/logo.png",
			"PrimaryColor":   "#4f46e5",
			"SecondaryColor": "#0ea5e9",
		},
	})
	for _, want := range []string{
		"Acme &lt;script&gt;alert(1)&lt;/script&gt;",
		"https://cdn.example.test/logo.png",
		"--sso-primary: #4f46e5",
		"--sso-secondary: #0ea5e9",
	} {
		if !strings.Contains(brandedLogin, want) {
			t.Fatalf("branded admin SSO login page is missing %q", want)
		}
	}
	if strings.Contains(brandedLogin, "<script>alert(1)</script>") {
		t.Fatal("branded admin SSO login page rendered raw script markup")
	}

	account := renderTemplateForTest(t, "my_account", map[string]interface{}{
		"Theme":      "light",
		"CSRFToken":  "csrf-token",
		"ActivePage": "my-account",
		"Data": map[string]interface{}{
			"Email":        "alice@example.com",
			"TwoFAEnabled": true,
			"TwoFAMethod":  "totp",
			"SSOEnabled":   true,
			"SSOLinks": []map[string]interface{}{
				{
					"ID": "link-1", "ProviderName": "Corp IdP", "ProviderKind": "oidc",
					"OrganizationName": "Acme", "Email": "alice@example.com",
					"Subject": "subject-1", "Enabled": true, "LastLoginAt": "2027-01-01 12:00",
				},
			},
			"SSOProviders": []map[string]interface{}{
				{"ID": "provider-2", "Name": "Backup SAML", "Kind": "saml", "OrganizationName": "Acme"},
			},
		},
	})
	for _, want := range []string{
		"Organization SSO",
		"Corp IdP",
		"Acme",
		`action="/gui/my-account/sso/links/link-1/toggle"`,
		`action="/gui/my-account/sso/links/link-1/delete"`,
		`action="/gui/my-account/sso/link"`,
		`name="_csrf" value="csrf-token"`,
		`value="provider-2"`,
		"Local password, 2FA and passkey sign-in remain available as break-glass.",
	} {
		if !strings.Contains(account, want) {
			t.Fatalf("My Account SSO section is missing %q", want)
		}
	}
}
