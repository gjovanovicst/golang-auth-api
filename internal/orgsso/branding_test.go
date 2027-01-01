package orgsso

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

func TestOrganizationSSOBrandingLifecycle(t *testing.T) {
	store := newMemStore()
	organizationID := uuid.New()
	store.orgNames[organizationID] = "Acme"
	service := NewService(store, nil)

	branding, err := service.ResolveBranding(organizationID)
	if err != nil {
		t.Fatal(err)
	}
	if branding.DisplayName != "Acme" || branding.LogoURL != "" || branding.PrimaryColor != "" || branding.SecondaryColor != "" {
		t.Fatalf("fallback branding=%+v", branding)
	}

	stored, err := service.SetBranding(organizationID, BrandingInput{
		DisplayName:    "  Acme SSO  ",
		LogoURL:        "  https://cdn.example.com/logo.png  ",
		PrimaryColor:   " #4f46e5 ",
		SecondaryColor: " #0ea5e9 ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored == nil || stored.DisplayName != "Acme SSO" || stored.LogoURL != "https://cdn.example.com/logo.png" ||
		stored.PrimaryColor != "#4f46e5" || stored.SecondaryColor != "#0ea5e9" {
		t.Fatalf("stored branding=%+v", stored)
	}
	resolved, err := service.ResolveBranding(organizationID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.DisplayName != "Acme SSO" || resolved.LogoURL != stored.LogoURL ||
		resolved.PrimaryColor != stored.PrimaryColor || resolved.SecondaryColor != stored.SecondaryColor {
		t.Fatalf("resolved branding=%+v", resolved)
	}

	cleared, err := service.SetBranding(organizationID, BrandingInput{})
	if err != nil || cleared != nil {
		t.Fatalf("clear branding=(%+v,%v)", cleared, err)
	}
	stored, err = service.GetBranding(organizationID)
	if err != nil || stored != nil {
		t.Fatalf("branding after clear=(%+v,%v)", stored, err)
	}
	resolved, err = service.ResolveBranding(organizationID)
	if err != nil || resolved.DisplayName != "Acme" {
		t.Fatalf("fallback after clear=(%+v,%v)", resolved, err)
	}

	if _, err := service.SetBranding(organizationID, BrandingInput{DisplayName: "Acme SSO"}); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteBranding(organizationID); err != nil {
		t.Fatal(err)
	}
	if stored, err := service.GetBranding(organizationID); err != nil || stored != nil {
		t.Fatalf("branding after delete=(%+v,%v)", stored, err)
	}
}

func TestOrganizationSSOBrandingValidation(t *testing.T) {
	store := newMemStore()
	organizationID := uuid.New()
	store.orgNames[organizationID] = "Acme"
	service := NewService(store, nil)

	invalid := []struct {
		name  string
		input BrandingInput
	}{
		{"display too long", BrandingInput{DisplayName: strings.Repeat("a", 101)}},
		{"display control", BrandingInput{DisplayName: "Acme\nCorp"}},
		{"display markup", BrandingInput{DisplayName: "Acme <script>"}},
		{"http logo", BrandingInput{LogoURL: "http://cdn.example.com/logo.png"}},
		{"javascript logo", BrandingInput{LogoURL: "javascript:alert(1)"}},
		{"localhost logo", BrandingInput{LogoURL: "https://localhost/logo.png"}},
		{"local suffix logo", BrandingInput{LogoURL: "https://cdn.example.local/logo.png"}},
		{"loopback logo", BrandingInput{LogoURL: "https://127.0.0.1/logo.png"}},
		{"private logo", BrandingInput{LogoURL: "https://10.0.0.8/logo.png"}},
		{"ipv6 loopback logo", BrandingInput{LogoURL: "https://[::1]/logo.png"}},
		{"cgnat logo", BrandingInput{LogoURL: "https://100.64.0.1/logo.png"}},
		{"credentialed logo", BrandingInput{LogoURL: "https://user:pass@cdn.example.com/logo.png"}},
		{"oversized logo", BrandingInput{LogoURL: "https://cdn.example.com/" + strings.Repeat("a", 2048)}},
		{"named color", BrandingInput{PrimaryColor: "red"}},
		{"short color", BrandingInput{PrimaryColor: "#12"}},
		{"alpha color", BrandingInput{PrimaryColor: "#12345678"}},
		{"bad hex color", BrandingInput{SecondaryColor: "#12gg45"}},
		{"css color injection", BrandingInput{SecondaryColor: "#123456; background:url(javascript:1)"}},
	}
	for _, testCase := range invalid {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := service.SetBranding(organizationID, testCase.input); err == nil {
				t.Fatalf("invalid branding accepted: %+v", testCase.input)
			}
		})
	}

	valid := []BrandingInput{
		{DisplayName: strings.Repeat("a", 100)},
		{LogoURL: "https://cdn.example.com/logo.png"},
		{LogoURL: "https://example.com/assets/logo.svg?v=2"},
		{PrimaryColor: "#abc", SecondaryColor: "#A1B2C3"},
	}
	for _, input := range valid {
		if _, err := service.SetBranding(organizationID, input); err != nil {
			t.Fatalf("valid branding rejected (%+v): %v", input, err)
		}
	}
}

func TestBrandingForApp(t *testing.T) {
	store := newMemStore()
	organizationID := uuid.New()
	appID := uuid.New()
	store.orgNames[organizationID] = "Acme"
	store.appOrgs[appID] = organizationID
	service := NewService(store, nil)

	branding, err := service.BrandingForApp(appID)
	if err != nil || branding.DisplayName != "Acme" {
		t.Fatalf("fallback app branding=(%+v,%v)", branding, err)
	}
	if _, err := service.SetBranding(organizationID, BrandingInput{
		DisplayName: "Acme SSO", LogoURL: "https://cdn.example.com/logo.png",
		PrimaryColor: "#4f46e5", SecondaryColor: "#0ea5e9",
	}); err != nil {
		t.Fatal(err)
	}
	branding, err = service.BrandingForApp(appID)
	if err != nil || branding.DisplayName != "Acme SSO" || branding.PrimaryColor != "#4f46e5" {
		t.Fatalf("app branding=(%+v,%v)", branding, err)
	}
}

func TestPublicProviderDiscoveryIncludesBranding(t *testing.T) {
	store := newMemStore()
	organizationID := uuid.New()
	appID := uuid.New()
	store.orgNames[organizationID] = "Acme"
	store.appOrgs[appID] = organizationID
	store.providers[uuid.New()] = &models.OrganizationSSOProvider{
		ID: uuid.New(), OrganizationID: organizationID, Kind: KindOIDC, Name: "Acme OIDC", Enabled: true,
	}
	service := NewService(store, nil)
	if _, err := service.SetBranding(organizationID, BrandingInput{
		DisplayName: "Acme SSO", LogoURL: "https://cdn.example.com/logo.png",
		PrimaryColor: "#4f46e5", SecondaryColor: "#0ea5e9",
	}); err != nil {
		t.Fatal(err)
	}
	login := &LoginService{Config: service, Users: fakeUserDirectory{orgID: organizationID}}
	handler := NewHandler(login)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/auth/sso/:app_id/providers", handler.Providers)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/auth/sso/"+appID.String()+"/providers", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Providers []struct {
			Name string `json:"name"`
		} `json:"providers"`
		SSORequired bool `json:"sso_required"`
		Branding    struct {
			DisplayName    string `json:"display_name"`
			LogoURL        string `json:"logo_url"`
			PrimaryColor   string `json:"primary_color"`
			SecondaryColor string `json:"secondary_color"`
		} `json:"branding"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Providers) != 1 || response.Providers[0].Name != "Acme OIDC" || response.SSORequired {
		t.Fatalf("provider response=%+v", response)
	}
	if response.Branding.DisplayName != "Acme SSO" || response.Branding.LogoURL != "https://cdn.example.com/logo.png" ||
		response.Branding.PrimaryColor != "#4f46e5" || response.Branding.SecondaryColor != "#0ea5e9" {
		t.Fatalf("branding response=%+v", response.Branding)
	}
}
