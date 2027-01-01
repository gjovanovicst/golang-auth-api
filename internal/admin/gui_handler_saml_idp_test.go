package admin

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/samlidp"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func TestSAMLIdPFormDefaultsAndErrors(t *testing.T) {
	form := defaultSAMLProviderForm()
	if form.NameIDFormat != samlidp.NameIDPersistent || !form.Enabled || form.AttributeMapping == "" {
		t.Fatalf("default form = %+v", form)
	}
	if got := samlGUIError(errors.New("saml idp: validation: name is required"), "fallback"); got != "name is required" {
		t.Fatalf("samlGUIError = %q", got)
	}
	if got := samlGUIError(nil, "fallback"); got != "fallback" {
		t.Fatalf("samlGUIError(nil) = %q", got)
	}
}

func TestSAMLConfigViewDefaults(t *testing.T) {
	service := samlidp.NewService(nil, nil, "https://auth.example.test")
	appID := uuid.New()
	view := samlConfigView(service, appID, nil)
	if view.Configured || view.Enabled {
		t.Fatalf("empty config view = %+v", view)
	}
	if view.MetadataURL != "https://auth.example.test/saml/idp/"+appID.String()+"/metadata" {
		t.Fatalf("metadata URL = %q", view.MetadataURL)
	}
	if view.EntityID != view.MetadataURL {
		t.Fatalf("default entity ID = %q, want metadata URL", view.EntityID)
	}
}

func TestSAMLIdPPageRendersWithoutApplication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	handler := &GUIHandler{SAMLService: samlidp.NewService(nil, nil, "https://auth.example.test")}
	router := gin.New()
	router.HTMLRender = renderer
	router.GET("/gui/saml-idp", func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, uuid.New())
		c.Set(web.GUIAdminUsernameKey, "owner")
		c.Set(web.CSRFTokenKey, "csrf-token")
		handler.SAMLIdPPage(c)
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/gui/saml-idp", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	body := recorder.Body.String()
	for _, want := range []string{"SAML IdP", "Select an application", `/gui/saml-idp`} {
		if !strings.Contains(body, want) {
			t.Fatalf("SAML IdP page is missing %q", want)
		}
	}
}

func TestSAMLIdPPageUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/gui/saml-idp", (&GUIHandler{}).SAMLIdPPage)
	router.POST("/gui/saml-idp/config", (&GUIHandler{}).SAMLIdPConfigSave)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/gui/saml-idp", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/gui/saml-idp/config", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("mutation status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
}
