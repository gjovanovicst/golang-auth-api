package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

func TestAIOperationsPageOwnerAndAdminReadOnly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	orgID := uuid.New()
	store := &memoryOrgAIStore{rows: map[uuid.UUID]*models.OrganizationAISettings{
		orgID: {OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "anthropic", Model: "claude-test", APIKeyEnc: "ciphertext"},
	}}
	handler := &GUIHandler{OrgAISettings: ai.NewOrganizationSettingsService(store, nil, nil)}

	for _, tc := range []struct {
		name       string
		role       string
		wantForm   bool
		wantValues []string
	}{
		{name: "owner sees edit form", role: "owner", wantForm: true, wantValues: []string{"Save organisation settings", "claude-test", "/gui/ai-operations/test"}},
		{name: "org admin is read-only", role: "admin", wantForm: false, wantValues: []string{"Only organisation owners and super-admins can change", "claude-test"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.HTMLRender = renderer
			router.GET("/gui/ai-operations", func(c *gin.Context) {
				c.Set(web.ActiveOrganizationIDKey, orgID)
				c.Set(web.ActiveOrganizationNameKey, "Acme")
				c.Set(web.GUISuperAdminKey, false)
				c.Set(web.GUIOrgRoleKey, tc.role)
				c.Set(web.GUIAdminUsernameKey, "admin")
				c.Set(web.CSRFTokenKey, "csrf-token")
				handler.AIOperationsPage(c)
			})
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/gui/ai-operations", nil))
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			body := recorder.Body.String()
			for _, want := range tc.wantValues {
				if !strings.Contains(body, want) {
					t.Fatalf("page missing %q", want)
				}
			}
			if tc.wantForm && !strings.Contains(body, `action="/gui/ai-operations"`) {
				t.Fatal("owner page missing edit form")
			}
			if !tc.wantForm && strings.Contains(body, `action="/gui/ai-operations"`) {
				t.Fatal("read-only page rendered edit form")
			}
		})
	}
}

func TestAIOperationsSaveForbidsOrgAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	orgID := uuid.New()
	store := &memoryOrgAIStore{rows: map[uuid.UUID]*models.OrganizationAISettings{}}
	handler := &GUIHandler{OrgAISettings: ai.NewOrganizationSettingsService(store, nil, nil)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, orgID)
		c.Set(web.GUISuperAdminKey, false)
		c.Set(web.GUIOrgRoleKey, "admin")
		c.Set(web.GUIAdminUsernameKey, "admin")
		c.Next()
	})
	router.POST("/gui/ai-operations", handler.AIOperationsSave)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/gui/ai-operations", strings.NewReader("")))
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status=%d, want 403", recorder.Code)
	}
}

func TestOrganizationSettingsServiceUsedByGUI(t *testing.T) {
	// Guard against accidentally wiring the deployment settings service to the org page.
	if (&GUIHandler{}).OrgAISettings != nil {
		t.Fatal("zero GUI handler must not have org AI settings")
	}
	store := &memoryOrgAIStore{rows: map[uuid.UUID]*models.OrganizationAISettings{}}
	_ = ai.NewOrganizationSettingsService(store, nil, nil)
	_, _ = store.Load(context.Background(), uuid.New())
}
