package web

import (
	"strings"
	"testing"
)

func TestSAMLIdPTemplate(t *testing.T) {
	page := renderTemplateForTest(t, "saml_idp", map[string]interface{}{
		"ActivePage": "saml-idp",
		"CSRFToken":  "csrf",
		"Data": map[string]interface{}{
			"AppID":   "app-1",
			"AppName": "Acme",
			"Apps": []map[string]interface{}{
				{"ID": "app-1", "Name": "Acme", "TenantName": "Acme Tenant"},
			},
			"Config": map[string]interface{}{
				"Configured":             true,
				"Enabled":                true,
				"EntityID":               "https://auth.example.test/saml/idp/app-1/metadata",
				"EntityIDOverride":       "",
				"MetadataURL":            "https://auth.example.test/saml/idp/app-1/metadata",
				"SSOURL":                 "https://auth.example.test/saml/idp/app-1/sso",
				"SLOURL":                 "https://auth.example.test/saml/idp/app-1/slo",
				"CurrentKeyID":           "key-1",
				"PreviousKeyID":          "key-0",
				"CertificatePEM":         "PUBLIC CERT",
				"PreviousCertificatePEM": "PUBLIC PREVIOUS",
			},
			"Providers": []map[string]interface{}{
				{
					"ID": "sp-1", "Name": "Example SP", "EntityID": "https://sp.example.test/entity",
					"ACSURL": "https://sp.example.test/acs", "SLOURL": "https://sp.example.test/slo",
					"NameIDFormat": "persistent", "Enabled": true, "HasMetadata": true,
				},
			},
			"EditingID": "sp-1",
			"Form": map[string]interface{}{
				"Name": "Example SP", "EntityID": "https://sp.example.test/entity",
				"ACSURL": "https://sp.example.test/acs", "SLOURL": "https://sp.example.test/slo",
				"NameIDFormat": "persistent", "AttributeMapping": `{"email":"email"}`,
				"MetadataXML": "<EntityDescriptor/>", "Enabled": true,
			},
			"Success": "SAML service provider saved.",
			"Error":   "",
		},
	})
	for _, want := range []string{
		`href="/gui/saml-idp"`,
		`data-page="saml-idp"`,
		`action="/gui/saml-idp/config"`,
		`action="/gui/saml-idp/rotate-key"`,
		`action="/gui/saml-idp/service-providers"`,
		`action="/gui/saml-idp/service-providers/sp-1/delete"`,
		`name="metadata_xml"`,
		`name="attribute_mapping"`,
		`name="name_id_format"`,
		`SAML service provider saved.`,
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("SAML IdP page is missing %q", want)
		}
	}
	if strings.Contains(page, "PRIVATE KEY") {
		t.Fatal("SAML IdP page rendered private key material")
	}
}

func TestSAMLLoginAndErrorTemplates(t *testing.T) {
	login := renderTemplateForTest(t, "saml_login", map[string]interface{}{
		"AppID":               "app-1",
		"AppName":             "Acme",
		"SPName":              "Example SP",
		"State":               "state-token",
		"PasskeyLoginEnabled": true,
		"Theme":               "light",
	})
	for _, want := range []string{
		"Sign in",
		"Example SP",
		"Sign in with a passkey",
		`id="passwordForm"`,
		`id="twofaForm"`,
		"/2fa/login-verify",
		"state: state",
		"data-app-id=\"app-1\"",
	} {
		if !strings.Contains(login, want) {
			t.Fatalf("SAML login page is missing %q", want)
		}
	}
	errorPage := renderTemplateForTest(t, "saml_error", map[string]interface{}{
		"Message": "Sign-in request expired.",
		"Theme":   "light",
	})
	if !strings.Contains(errorPage, "Sign-in request expired.") ||
		!strings.Contains(errorPage, "Sign-in could not be completed") {
		t.Fatalf("SAML error page is missing the generic message: %s", errorPage)
	}
}
