package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/provisioning"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

const scimTargetSecret = "scim-target-canary-credential"

func setupSCIMTargets(t *testing.T) (*provisioning.Service, *GUIHandler, *models.Organization, *models.Application, *models.Team) {
	t.Helper()
	db, handler, org, _ := setupAdminSSOIntegration(t)
	if err := db.AutoMigrate(&models.Tenant{}, &models.Application{}, &models.Team{}, &models.SCIMTarget{}, &models.SCIMTargetTeam{}); err != nil {
		t.Fatal(err)
	}
	tenant := &models.Tenant{ID: uuid.New(), OrganizationID: org.ID, Name: "Tenant"}
	app := &models.Application{ID: uuid.New(), TenantID: tenant.ID, Name: "Portal app"}
	team := &models.Team{ID: uuid.New(), OrganizationID: org.ID, Name: "Support <team>"}
	for _, row := range []interface{}{tenant, app, team} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	cipher, err := webhook.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	service := provisioning.NewService(db, cipher, "https://auth.example.com")
	handler.ProvisioningService = service
	return service, handler, org, app, team
}

func TestSCIMTargetAPI(t *testing.T) {
	service, guiHandler, org, app, team := setupSCIMTargets(t)
	handler := NewHandler(guiHandler.Repo, nil)
	handler.ProvisioningService = service

	organizationID := org.ID
	router := gin.New()
	superAdmin := true
	router.Use(func(c *gin.Context) {
		c.Set(web.AdminSuperAdminKey, superAdmin)
		c.Set(web.ActiveOrganizationIDKey, organizationID)
	})
	router.GET("/admin/scim-targets", handler.ListSCIMTargets)
	router.POST("/admin/scim-targets", handler.CreateSCIMTarget)
	router.GET("/admin/scim-targets/:id", handler.GetSCIMTarget)
	router.PUT("/admin/scim-targets/:id", handler.UpdateSCIMTarget)
	router.DELETE("/admin/scim-targets/:id", handler.DeleteSCIMTarget)
	router.POST("/admin/scim-targets/:id/test", handler.TestSCIMTarget)

	call := func(method, path, body string, want int) []byte {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != want {
			t.Fatalf("%s %s: status=%d want=%d body=%s", method, path, recorder.Code, want, recorder.Body)
		}
		if strings.Contains(recorder.Body.String(), scimTargetSecret) || strings.Contains(recorder.Body.String(), "credential_enc") {
			t.Fatalf("%s %s returned the credential: %s", method, path, recorder.Body)
		}
		return recorder.Body.Bytes()
	}

	body := `{"name":"Helpdesk","base_url":"https://scim.example.com/v2","credential":"` + scimTargetSecret +
		`","application_id":"` + app.ID.String() + `","team_ids":["` + team.ID.String() + `"]}`
	var created dto.SCIMTargetResponse
	if err := json.Unmarshal(call(http.MethodPost, "/admin/scim-targets", body, http.StatusCreated), &created); err != nil {
		t.Fatal(err)
	}
	if created.Enabled || created.Scope != "application" || created.ApplicationID != app.ID.String() || len(created.TeamIDs) != 1 {
		t.Fatalf("created=%+v", created)
	}
	path := "/admin/scim-targets/" + created.ID
	call(http.MethodPost, "/admin/scim-targets", body, http.StatusConflict)
	call(http.MethodPost, "/admin/scim-targets", `{`, http.StatusBadRequest)
	call(http.MethodPut, path, `{"base_url":"https://evil.example.net"}`, http.StatusBadRequest)
	call(http.MethodPut, path, `{"enabled":true}`, http.StatusOK)
	var list dto.SCIMTargetListResponse
	if err := json.Unmarshal(call(http.MethodGet, "/admin/scim-targets", "", http.StatusOK), &list); err != nil || len(list.Targets) != 1 || !list.Targets[0].Enabled {
		t.Fatalf("list=%+v err=%v", list, err)
	}

	organizationID = uuid.New()
	call(http.MethodGet, path, "", http.StatusNotFound)
	call(http.MethodPut, path, `{"enabled":false}`, http.StatusNotFound)
	call(http.MethodPost, path+"/test", "", http.StatusNotFound)
	call(http.MethodDelete, path, "", http.StatusNotFound)
	organizationID = uuid.Nil
	call(http.MethodGet, "/admin/scim-targets", "", http.StatusBadRequest)

	organizationID = org.ID
	superAdmin = false
	call(http.MethodGet, "/admin/scim-targets", "", http.StatusForbidden)
	call(http.MethodPost, path+"/test", "", http.StatusForbidden)
	superAdmin = true
	call(http.MethodGet, "/admin/scim-targets/not-a-uuid", "", http.StatusNotFound)
	call(http.MethodDelete, path, "", http.StatusNoContent)
	call(http.MethodGet, path, "", http.StatusNotFound)
}

func TestSCIMTargetGUI(t *testing.T) {
	service, handler, org, app, team := setupSCIMTargets(t)
	renderer, err := web.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	role := "owner"
	router := gin.New()
	router.HTMLRender = renderer
	router.Use(func(c *gin.Context) {
		c.Set(web.ActiveOrganizationIDKey, org.ID)
		c.Set(web.GUIAdminUsernameKey, "alice")
		c.Set(web.GUISuperAdminKey, false)
		c.Set(web.GUIOrgRoleKey, role)
	})
	router.GET("/gui/scim/targets", handler.SCIMTargetList)
	router.GET("/gui/scim/targets/new", handler.SCIMTargetNew)
	router.GET("/gui/scim/targets/:id/edit", handler.SCIMTargetEdit)
	router.POST("/gui/scim/targets", handler.SCIMTargetCreate)
	router.PUT("/gui/scim/targets/:id", handler.SCIMTargetUpdate)
	router.DELETE("/gui/scim/targets/:id", handler.SCIMTargetDelete)
	router.POST("/gui/scim/targets/:id/test", handler.SCIMTargetTest)

	call := func(method, path string, form url.Values, status int, want ...string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != status {
			t.Fatalf("%s %s: status=%d body=%s", method, path, recorder.Code, recorder.Body)
		}
		for _, text := range want {
			if !strings.Contains(recorder.Body.String(), text) {
				t.Fatalf("%s %s: missing %q in %s", method, path, text, recorder.Body)
			}
		}
		if strings.Contains(recorder.Body.String(), scimTargetSecret) {
			t.Fatalf("%s %s rendered the credential", method, path)
		}
		return recorder
	}

	call(http.MethodGet, "/gui/scim/targets", nil, 200, "No SCIM targets yet")
	call(http.MethodGet, "/gui/scim/targets/new", nil, 200, "Portal app", "Support &lt;team&gt;", `hx-post="/gui/scim/targets"`)

	form := url.Values{
		"name": {"Helpdesk"}, "base_url": {"http://scim.example.com/v2"}, "credential": {scimTargetSecret},
		"scope": {"application"}, "application_id": {app.ID.String()}, "team_ids": {team.ID.String()},
	}
	// A refused save keeps the entered values, except the credential, and stays in the form.
	failed := call(http.MethodPost, "/gui/scim/targets", form, 200, "must use https", `value="Helpdesk"`, "selected")
	if failed.Header().Get("HX-Retarget") != "#scim-target-form" || failed.Header().Get("HX-Trigger") != "" {
		t.Fatalf("headers=%v", failed.Header())
	}
	form.Set("base_url", "https://scim.example.com/v2")
	saved := call(http.MethodPost, "/gui/scim/targets", form, 200, "Helpdesk", "Portal app", "Disabled")
	if saved.Header().Get("HX-Trigger") != "scimTargetSaved" || saved.Header().Get("HX-Retarget") != "" {
		t.Fatalf("headers=%v", saved.Header())
	}
	targets, err := service.ListTargets(org.ID)
	if err != nil || len(targets) != 1 || targets[0].CreatedBy != "gui:alice" {
		t.Fatalf("targets=%+v err=%v", targets, err)
	}
	path := "/gui/scim/targets/" + targets[0].ID.String()
	call(http.MethodGet, path+"/edit", nil, 200, "Stored; leave empty to keep", `hx-put="`+path+`"`)
	missing := call(http.MethodGet, "/gui/scim/targets/"+uuid.NewString()+"/edit", nil, 200, "not found")
	if missing.Header().Get("HX-Retarget") != "#scim-targets" {
		t.Fatalf("headers=%v", missing.Header())
	}

	// The application list stays in the form when the whole organisation is selected.
	form.Set("credential", "")
	form.Set("scope", "organization")
	form.Set("enabled", "on")
	form.Del("team_ids")
	call(http.MethodPut, path, form, 200, "Whole organisation", "Enabled")

	role = "admin"
	for _, request := range []struct{ method, path string }{
		{http.MethodGet, "/gui/scim/targets"}, {http.MethodGet, "/gui/scim/targets/new"}, {http.MethodGet, path + "/edit"},
		{http.MethodPost, "/gui/scim/targets"}, {http.MethodPut, path}, {http.MethodDelete, path}, {http.MethodPost, path + "/test"},
	} {
		call(request.method, request.path, form, http.StatusForbidden)
	}

	role = "owner"
	call(http.MethodDelete, path, nil, 200, "Target deleted", "No SCIM targets yet")
}
