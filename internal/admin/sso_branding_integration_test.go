package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func TestOrganizationSSOBrandingAPI(t *testing.T) {
	db, guiHandler, org, _ := setupAdminSSOIntegration(t)
	apiHandler := NewHandler(guiHandler.Repo, nil)
	apiHandler.SSOService = guiHandler.SSOService

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, org.ID)
		c.Next()
	})
	router.GET("/admin/organizations/:id/sso-branding", apiHandler.GetOrganizationSSOBranding)
	router.PUT("/admin/organizations/:id/sso-branding", apiHandler.UpdateOrganizationSSOBranding)
	router.DELETE("/admin/organizations/:id/sso-branding", apiHandler.DeleteOrganizationSSOBranding)

	requestJSON := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			request.Header.Set("Content-Type", "application/json")
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != want {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, recorder.Code, want, recorder.Body.String())
		}
		return recorder
	}
	decode := func(recorder *httptest.ResponseRecorder) dto.OrganizationSSOBrandingResponse {
		t.Helper()
		var response dto.OrganizationSSOBrandingResponse
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}

	getPath := "/admin/organizations/" + org.ID.String() + "/sso-branding"
	fallback := decode(requestJSON(http.MethodGet, getPath, "", http.StatusOK))
	if fallback.OrganizationName != org.Name || fallback.EffectiveDisplayName != org.Name ||
		fallback.HasBranding || fallback.DisplayName != "" || fallback.LogoURL != "" ||
		fallback.PrimaryColor != "" || fallback.SecondaryColor != "" {
		t.Fatalf("fallback branding=%+v", fallback)
	}

	updated := decode(requestJSON(http.MethodPut, getPath,
		`{"display_name":"Acme Identity","logo_url":"https://cdn.example.com/logo.png","primary_color":"#4f46e5","secondary_color":"#0ea5e9"}`,
		http.StatusOK))
	if !updated.HasBranding || updated.DisplayName != "Acme Identity" || updated.EffectiveDisplayName != "Acme Identity" ||
		updated.LogoURL != "https://cdn.example.com/logo.png" || updated.PrimaryColor != "#4f46e5" ||
		updated.SecondaryColor != "#0ea5e9" || updated.UpdatedAt == nil {
		t.Fatalf("updated branding=%+v", updated)
	}

	for _, body := range []string{
		`{"logo_url":"http://cdn.example.com/logo.png"}`,
		`{"logo_url":"https://127.0.0.1/logo.png"}`,
		`{"primary_color":"red"}`,
		`{"secondary_color":"#12345"}`,
		`{"display_name":"<script>alert(1)</script>"}`,
	} {
		requestJSON(http.MethodPut, getPath, body, http.StatusBadRequest)
	}

	other := &models.Organization{ID: uuid.New(), Name: "Other Org"}
	if err := db.Create(other).Error; err != nil {
		t.Fatal(err)
	}
	requestJSON(http.MethodGet, "/admin/organizations/"+other.ID.String()+"/sso-branding", "", http.StatusBadRequest)
	requestJSON(http.MethodPut, "/admin/organizations/"+other.ID.String()+"/sso-branding",
		`{"display_name":"Hijacked"}`, http.StatusBadRequest)

	removed := requestJSON(http.MethodDelete, getPath, "", http.StatusOK)
	if !strings.Contains(removed.Body.String(), "deleted") {
		t.Fatalf("delete response=%s", removed.Body.String())
	}
	fallback = decode(requestJSON(http.MethodGet, getPath, "", http.StatusOK))
	if fallback.HasBranding || fallback.EffectiveDisplayName != org.Name {
		t.Fatalf("branding after delete=%+v", fallback)
	}
}

func TestOrganizationSSOBrandingGUIPanel(t *testing.T) {
	_, handler, org, _ := setupAdminSSOIntegration(t)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.HTMLRender = renderer
	router.Use(func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, org.ID)
		c.Set(web.ActiveOrganizationNameKey, org.Name)
		c.Set(web.GUIAdminUsernameKey, "owner")
		c.Set(web.GUISuperAdminKey, false)
		c.Set(web.GUIOrgRoleKey, "owner")
		c.Set(web.CSRFTokenKey, "csrf-token")
		c.Next()
	})
	router.GET("/gui/sso/branding", handler.SSOBrandingPanel)
	router.PUT("/gui/sso/branding", handler.SSOBrandingSave)
	router.DELETE("/gui/sso/branding", handler.SSOBrandingDelete)

	form := url.Values{
		"display_name":    {"Acme Identity"},
		"logo_url":        {"https://cdn.example.com/logo.png"},
		"primary_color":   {"#4f46e5"},
		"secondary_color": {"#0ea5e9"},
	}
	putRequest := httptest.NewRequest(http.MethodPut, "/gui/sso/branding", strings.NewReader(form.Encode()))
	putRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	putRecorder := httptest.NewRecorder()
	router.ServeHTTP(putRecorder, putRequest)
	if putRecorder.Code != http.StatusOK {
		t.Fatalf("save branding status=%d body=%s", putRecorder.Code, putRecorder.Body.String())
	}
	for _, want := range []string{"SSO branding saved.", "Acme Identity", "https://cdn.example.com/logo.png", "#4f46e5", "#0ea5e9"} {
		if !strings.Contains(putRecorder.Body.String(), want) {
			t.Fatalf("branding panel missing %q", want)
		}
	}

	getRecorder := httptest.NewRecorder()
	router.ServeHTTP(getRecorder, httptest.NewRequest(http.MethodGet, "/gui/sso/branding", nil))
	if getRecorder.Code != http.StatusOK || !strings.Contains(getRecorder.Body.String(), `hx-delete="/gui/sso/branding"`) {
		t.Fatalf("branding panel after save: status=%d body=%s", getRecorder.Code, getRecorder.Body.String())
	}

	invalidForm := url.Values{"primary_color": {"javascript:alert(1)"}}
	invalidRequest := httptest.NewRequest(http.MethodPut, "/gui/sso/branding", strings.NewReader(invalidForm.Encode()))
	invalidRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	invalidRecorder := httptest.NewRecorder()
	router.ServeHTTP(invalidRecorder, invalidRequest)
	if invalidRecorder.Code != http.StatusOK || !strings.Contains(invalidRecorder.Body.String(), "hex colour token") {
		t.Fatalf("invalid branding panel: status=%d body=%s", invalidRecorder.Code, invalidRecorder.Body.String())
	}

	deleteRecorder := httptest.NewRecorder()
	router.ServeHTTP(deleteRecorder, httptest.NewRequest(http.MethodDelete, "/gui/sso/branding", nil))
	if deleteRecorder.Code != http.StatusOK || !strings.Contains(deleteRecorder.Body.String(), "SSO branding removed") {
		t.Fatalf("remove branding panel: status=%d body=%s", deleteRecorder.Code, deleteRecorder.Body.String())
	}
}

func TestAdminSSOLoginDiscoveryShowsBranding(t *testing.T) {
	db, handler, org, _ := setupAdminSSOIntegration(t)
	verifiedAt := time.Now().UTC()
	if err := db.Create(&models.OrganizationDomain{
		OrganizationID: org.ID, Domain: "example.com", VerificationToken: "branding-test", VerifiedAt: &verifiedAt,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := handler.SSOService.SetBranding(org.ID, orgsso.BrandingInput{
		DisplayName: "Acme Identity", LogoURL: "https://cdn.example.com/logo.png",
		PrimaryColor: "#4f46e5", SecondaryColor: "#0ea5e9",
	}); err != nil {
		t.Fatal(err)
	}
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.HTMLRender = renderer
	router.POST("/gui/sso/login", handler.AdminSSOLoginDiscover)
	form := url.Values{"email": {"alice@example.com"}, "redirect": {"/gui/"}}
	request := httptest.NewRequest(http.MethodPost, "/gui/sso/login", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("discovery status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, want := range []string{"Acme Identity", "https://cdn.example.com/logo.png", "--sso-primary: #4f46e5", "--sso-secondary: #0ea5e9", "Corp IdP"} {
		if !strings.Contains(body, want) {
			t.Fatalf("admin SSO discovery page is missing %q", want)
		}
	}
}
