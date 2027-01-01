package samlidp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type testAppLookup struct {
	apps map[string]*models.Application
}

func (f testAppLookup) GetAppByID(id string) (*models.Application, error) {
	app, ok := f.apps[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return app, nil
}

type testOrgChecker struct {
	allowed map[string]map[string]bool
}

func (f testOrgChecker) AppBelongsToOrganization(appID, organizationID string) (bool, error) {
	return f.allowed[organizationID][appID], nil
}

func samlIDPTestRouter(handler *Handler, organizationID uuid.UUID) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	admin := router.Group("/admin")
	admin.Use(func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, organizationID)
		c.Next()
	})
	admin.GET("/apps/:id/saml-idp", handler.GetConfig)
	admin.PUT("/apps/:id/saml-idp", handler.UpdateConfig)
	admin.POST("/apps/:id/saml-idp/rotate-key", handler.RotateKey)
	admin.GET("/apps/:id/saml-idp/service-providers", handler.ListServiceProviders)
	admin.POST("/apps/:id/saml-idp/service-providers", handler.CreateServiceProvider)
	admin.GET("/apps/:id/saml-idp/service-providers/:provider_id", handler.GetServiceProvider)
	admin.PUT("/apps/:id/saml-idp/service-providers/:provider_id", handler.UpdateServiceProvider)
	admin.DELETE("/apps/:id/saml-idp/service-providers/:provider_id", handler.DeleteServiceProvider)
	router.GET("/saml/idp/:app_id/metadata", handler.Metadata)
	return router
}

func samlRequest(t *testing.T, router *gin.Engine, method, path, body string, wantStatus int) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != wantStatus {
		t.Fatalf("%s %s status = %d, want %d; body=%s", method, path, recorder.Code, wantStatus, recorder.Body.String())
	}
	return recorder
}

func TestAdminSAMLIdPAPIAndMetadata(t *testing.T) {
	service, _, _ := newTestService(t)
	organizationID := uuid.New()
	appID := uuid.New()
	app := &models.Application{ID: appID, TenantID: uuid.New(), Name: "Test App"}
	handler := NewHandler(service, testAppLookup{apps: map[string]*models.Application{appID.String(): app}}, testOrgChecker{
		allowed: map[string]map[string]bool{organizationID.String(): {appID.String(): true}},
	})
	router := samlIDPTestRouter(handler, organizationID)

	config := samlRequest(t, router, http.MethodGet, "/admin/apps/"+appID.String()+"/saml-idp", "", http.StatusOK)
	var configResponse struct {
		Configured bool   `json:"configured"`
		Enabled    bool   `json:"enabled"`
		EntityID   string `json:"entity_id"`
	}
	if err := json.Unmarshal(config.Body.Bytes(), &configResponse); err != nil {
		t.Fatalf("decode empty config: %v", err)
	}
	if configResponse.Configured || configResponse.Enabled || configResponse.EntityID == "" {
		t.Fatalf("empty config = %+v", configResponse)
	}

	config = samlRequest(t, router, http.MethodPut, "/admin/apps/"+appID.String()+"/saml-idp", `{"enabled":true}`, http.StatusOK)
	if err := json.Unmarshal(config.Body.Bytes(), &configResponse); err != nil {
		t.Fatalf("decode enabled config: %v", err)
	}
	if !configResponse.Configured || !configResponse.Enabled {
		t.Fatalf("enabled config = %+v", configResponse)
	}

	createBody := `{"name":"Test SP","entity_id":"https://sp.example.test/entity","acs_url":"https://sp.example.test/acs","slo_url":"https://sp.example.test/slo","name_id_format":"emailAddress","attribute_mapping":{"email":"mail","givenName":"given","familyName":"family","name":"display"}}`
	created := samlRequest(t, router, http.MethodPost, "/admin/apps/"+appID.String()+"/saml-idp/service-providers", createBody, http.StatusCreated)
	var spResponse struct {
		ID           string `json:"id"`
		EntityID     string `json:"entity_id"`
		NameIDFormat string `json:"name_id_format"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &spResponse); err != nil {
		t.Fatalf("decode created SP: %v", err)
	}
	if spResponse.ID == "" || spResponse.EntityID != "https://sp.example.test/entity" || spResponse.NameIDFormat != NameIDEmail {
		t.Fatalf("created SP = %+v", spResponse)
	}

	samlRequest(t, router, http.MethodGet, "/admin/apps/"+appID.String()+"/saml-idp/service-providers", "", http.StatusOK)
	samlRequest(t, router, http.MethodGet, "/admin/apps/"+appID.String()+"/saml-idp/service-providers/"+spResponse.ID, "", http.StatusOK)
	samlRequest(t, router, http.MethodPost, "/admin/apps/"+appID.String()+"/saml-idp/rotate-key", "", http.StatusOK)

	metadata := samlRequest(t, router, http.MethodGet, "/saml/idp/"+appID.String()+"/metadata", "", http.StatusOK)
	if contentType := metadata.Header().Get("Content-Type"); !strings.Contains(contentType, "application/samlmetadata+xml") {
		t.Fatalf("metadata content type = %q", contentType)
	}
	if !strings.Contains(metadata.Body.String(), "IDPSSODescriptor") || !strings.Contains(metadata.Body.String(), "X509Certificate") {
		t.Fatalf("metadata body missing IdP descriptors: %s", metadata.Body.String())
	}
	if strings.Contains(metadata.Body.String(), "PRIVATE KEY") {
		t.Fatal("metadata leaked private key")
	}

	samlRequest(t, router, http.MethodPut, "/admin/apps/"+appID.String()+"/saml-idp/service-providers/"+spResponse.ID, `{"name":"Test SP","entity_id":"https://sp.example.test/entity","acs_url":"https://sp.example.test/acs","enabled":false}`, http.StatusOK)
	samlRequest(t, router, http.MethodDelete, "/admin/apps/"+appID.String()+"/saml-idp/service-providers/"+spResponse.ID, "", http.StatusNoContent)
	samlRequest(t, router, http.MethodGet, "/admin/apps/"+appID.String()+"/saml-idp/service-providers/"+spResponse.ID, "", http.StatusNotFound)

	// Invalid data is rejected before storage.
	samlRequest(t, router, http.MethodPost, "/admin/apps/"+appID.String()+"/saml-idp/service-providers", `{"name":"Bad","entity_id":"https://sp.example.test/bad","acs_url":"http://sp.example.test/acs"}`, http.StatusBadRequest)
	samlRequest(t, router, http.MethodPut, "/admin/apps/"+appID.String()+"/saml-idp", `{"enabled":true,"entity_id":"not-a-url"}`, http.StatusBadRequest)
}

func TestAdminSAMLIdPAPIOrgScope(t *testing.T) {
	service, _, _ := newTestService(t)
	organizationID := uuid.New()
	appID := uuid.New()
	app := &models.Application{ID: appID, TenantID: uuid.New(), Name: "Other Org App"}
	handler := NewHandler(service, testAppLookup{apps: map[string]*models.Application{appID.String(): app}}, testOrgChecker{
		allowed: map[string]map[string]bool{organizationID.String(): {uuid.NewString(): true}},
	})
	router := samlIDPTestRouter(handler, organizationID)
	response := samlRequest(t, router, http.MethodGet, "/admin/apps/"+appID.String()+"/saml-idp", "", http.StatusNotFound)
	if !bytes.Contains(response.Body.Bytes(), []byte("Application not found")) {
		t.Fatalf("scope error body = %s", response.Body.String())
	}
}
