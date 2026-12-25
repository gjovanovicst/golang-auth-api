package admin

import (
	"encoding/json"
	"fmt"
	htmltemplate "html/template"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	oidcpkg "github.com/gjovanovicst/auth_api/internal/oidc"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// ============================================================
// OIDC Client Management GUI
// ============================================================

// OIDCClientListItem is the view model for the OIDC client list partial.
type OIDCClientListItem struct {
	ID                string
	AppID             string
	Name              string
	Description       string
	ClientID          string
	AllowedGrantTypes string
	AllowedScopes     string
	IsConfidential    bool
	IsActive          bool
	CreatedAtStr      string
	CreatedAtFull     string
}

// oidcClientListData is passed to the oidc_client_list partial.
type oidcClientListData struct {
	Clients    []OIDCClientListItem
	Page       int
	TotalPages int
	Total      int
	AppID      string
}

// oidcClientFormData is passed to the oidc_client_form partial.
type oidcClientFormData struct {
	ID                string
	AppID             string
	Name              string
	Description       string
	RedirectURIs      string
	AllowedGrantTypes string
	AllowedScopes     string
	RequireConsent    bool
	IsConfidential    bool
	PKCERequired      bool
	LogoURL           string
	LoginTheme        string
	LoginPrimaryColor string
	IsActive          bool
	Apps              []AppWithTenant
	IsEdit            bool
}

// oidcClientDeleteData is passed to the oidc_client_delete_confirm partial.
type oidcClientDeleteData struct {
	ID       string
	Name     string
	ClientID string
}

// oidcClientSecretRotatedData is passed to the oidc_client_secret_rotated partial.
type oidcClientSecretRotatedData struct {
	PlainSecret string
	ClientID    string
}

// OIDCClientsPage renders the full OIDC clients admin page.
// GET /gui/oidc-clients
func (h *GUIHandler) OIDCClientsPage(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	apps, err := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	if err != nil {
		apps = nil // Degrade gracefully
	}

	data := web.TemplateData{
		ActivePage:    "oidc-clients",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data:          apps,
	}
	c.HTML(http.StatusOK, "oidc_clients", data)
}

// OIDCClientList returns the OIDC client table HTML fragment for HTMX.
// GET /gui/oidc-clients/list
func (h *GUIHandler) OIDCClientList(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	pageSize := 15
	appIDStr := c.Query("app_id")

	var items []OIDCClientListItem
	var total int

	if appIDStr != "" {
		if !h.appInActiveOrganization(c, appIDStr) {
			c.String(http.StatusNotFound, `<div class="alert alert-danger">Application not found.</div>`)
			return
		}
		appID, err := uuid.Parse(appIDStr)
		if err != nil {
			c.String(http.StatusBadRequest, `<div class="alert alert-danger">Invalid application ID.</div>`)
			return
		}
		clients, err := h.OIDCService.ListClients(appID)
		if err != nil {
			c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load OIDC clients.</div>`)
			return
		}
		total = len(clients)
		start := (page - 1) * pageSize
		end := start + pageSize
		if start > total {
			start = total
		}
		if end > total {
			end = total
		}
		for _, cl := range clients[start:end] {
			items = append(items, OIDCClientListItem{
				ID:                cl.ID.String(),
				AppID:             cl.AppID.String(),
				Name:              cl.Name,
				Description:       cl.Description,
				ClientID:          cl.ClientID,
				AllowedGrantTypes: cl.AllowedGrantTypes,
				AllowedScopes:     cl.AllowedScopes,
				IsConfidential:    cl.IsConfidential,
				IsActive:          cl.IsActive,
				CreatedAtStr:      cl.CreatedAt.Format("Jan 2, 2006"),
				CreatedAtFull:     cl.CreatedAt.Format("2006-01-02 15:04:05"),
			})
		}
	} else {
		// List all apps and aggregate clients
		apps, err := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
		if err != nil {
			c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load applications.</div>`)
			return
		}
		for _, app := range apps {
			appID := app.ID // already uuid.UUID
			clients, listErr := h.OIDCService.ListClients(appID)
			if listErr != nil {
				continue
			}
			for _, cl := range clients {
				items = append(items, OIDCClientListItem{
					ID:                cl.ID.String(),
					AppID:             cl.AppID.String(),
					Name:              cl.Name,
					Description:       cl.Description,
					ClientID:          cl.ClientID,
					AllowedGrantTypes: cl.AllowedGrantTypes,
					AllowedScopes:     cl.AllowedScopes,
					IsConfidential:    cl.IsConfidential,
					IsActive:          cl.IsActive,
					CreatedAtStr:      cl.CreatedAt.Format("Jan 2, 2006"),
					CreatedAtFull:     cl.CreatedAt.Format("2006-01-02 15:04:05"),
				})
			}
		}
		total = len(items)
		start := (page - 1) * pageSize
		end := start + pageSize
		if start > total {
			start = total
			items = nil
		} else {
			if end > total {
				end = total
			}
			items = items[start:end]
		}
	}

	totalPages := int(math.Ceil(float64(total) / float64(pageSize)))
	if totalPages < 1 {
		totalPages = 1
	}

	c.HTML(http.StatusOK, "oidc_client_list", oidcClientListData{
		Clients:    items,
		Page:       page,
		TotalPages: totalPages,
		Total:      total,
		AppID:      appIDStr,
	})
}

// OIDCClientCreateForm returns the empty create form HTML fragment for HTMX.
// GET /gui/oidc-clients/new
func (h *GUIHandler) OIDCClientCreateForm(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	apps, err := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to load applications.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.HTML(http.StatusOK, "oidc_client_form", oidcClientFormData{
		AllowedGrantTypes: "authorization_code,refresh_token",
		AllowedScopes:     "openid profile email",
		IsConfidential:    true,
		RequireConsent:    true,
		IsActive:          true,
		LoginTheme:        "auto",
		Apps:              apps,
	})
}

// OIDCClientCreate handles creating a new OIDC client.
// POST /gui/oidc-clients
func (h *GUIHandler) OIDCClientCreate(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	appIDStr := c.PostForm("app_id")
	name := strings.TrimSpace(c.PostForm("name"))
	description := strings.TrimSpace(c.PostForm("description"))
	redirectURIs := strings.TrimSpace(c.PostForm("redirect_uris"))
	grantTypes := strings.TrimSpace(c.PostForm("allowed_grant_types"))
	scopes := strings.TrimSpace(c.PostForm("allowed_scopes"))
	logoURL := strings.TrimSpace(c.PostForm("logo_url"))
	loginTheme := strings.TrimSpace(c.PostForm("login_theme"))
	loginPrimaryColor := strings.TrimSpace(c.PostForm("login_primary_color"))
	isConfidential := c.PostForm("is_confidential") == "true"
	pkceRequired := c.PostForm("pkce_required") == "true"
	requireConsent := c.PostForm("require_consent") == "true"

	if loginTheme == "" {
		loginTheme = "auto"
	}

	if appIDStr == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Application is required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if name == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Client name is required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if redirectURIs == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Redirect URIs are required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if grantTypes == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Allowed grant types are required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if scopes == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Allowed scopes are required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	appID, err := uuid.Parse(appIDStr)
	if err != nil {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Invalid application ID.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if !h.appInActiveOrganization(c, appIDStr) {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Application not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	client, plainSecret, err := h.OIDCService.CreateClient(appID, name, description, redirectURIs, grantTypes, scopes, requireConsent, isConfidential, pkceRequired, logoURL, loginTheme, loginPrimaryColor)
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to create OIDC client. Please try again.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.Header("HX-Trigger", "oidcClientListRefresh")
	c.HTML(http.StatusOK, "oidc_client_secret_rotated", oidcClientSecretRotatedData{
		PlainSecret: plainSecret,
		ClientID:    client.ClientID,
	})
}

// OIDCClientEditForm returns the pre-filled edit form HTML fragment for HTMX.
// GET /gui/oidc-clients/:id/edit
func (h *GUIHandler) OIDCClientEditForm(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	idStr := c.Param("id")
	if _, err := uuid.Parse(idStr); err != nil {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Invalid client ID.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	client, ok := h.oidcClientInActiveOrganization(c, idStr)
	if !ok {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">OIDC client not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	apps, err := h.Repo.ListAppsWithTenantNameByOrganization(guiActiveOrganizationID(c))
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to load applications.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.HTML(http.StatusOK, "oidc_client_form", oidcClientFormData{
		ID:                client.ID.String(),
		AppID:             client.AppID.String(),
		Name:              client.Name,
		Description:       client.Description,
		RedirectURIs:      client.RedirectURIs,
		AllowedGrantTypes: client.AllowedGrantTypes,
		AllowedScopes:     client.AllowedScopes,
		RequireConsent:    client.RequireConsent,
		IsConfidential:    client.IsConfidential,
		PKCERequired:      client.PKCERequired,
		LogoURL:           client.LogoURL,
		LoginTheme:        client.LoginTheme,
		LoginPrimaryColor: client.LoginPrimaryColor,
		IsActive:          client.IsActive,
		Apps:              apps,
		IsEdit:            true,
	})
}

// OIDCClientUpdate handles updating an OIDC client.
// PUT /gui/oidc-clients/:id
func (h *GUIHandler) OIDCClientUpdate(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Invalid client ID.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if _, ok := h.oidcClientInActiveOrganization(c, idStr); !ok {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">OIDC client not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	description := strings.TrimSpace(c.PostForm("description"))
	redirectURIs := strings.TrimSpace(c.PostForm("redirect_uris"))
	grantTypes := strings.TrimSpace(c.PostForm("allowed_grant_types"))
	scopes := strings.TrimSpace(c.PostForm("allowed_scopes"))
	logoURL := strings.TrimSpace(c.PostForm("logo_url"))
	loginTheme := strings.TrimSpace(c.PostForm("login_theme"))
	loginPrimaryColor := strings.TrimSpace(c.PostForm("login_primary_color"))

	isConfidentialVal := c.PostForm("is_confidential") == "true"
	pkceVal := c.PostForm("pkce_required") == "true"
	consentVal := c.PostForm("require_consent") == "true"
	isActiveVal := c.PostForm("is_active") == "true"

	_, err = h.OIDCService.UpdateClient(
		id,
		name,
		description,
		redirectURIs,
		grantTypes,
		scopes,
		logoURL,
		loginTheme,
		loginPrimaryColor,
		&consentVal,
		&isConfidentialVal,
		&pkceVal,
		&isActiveVal,
	)
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to update OIDC client. Please try again.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.Header("HX-Trigger", "oidcClientListRefresh")
	c.String(http.StatusOK,
		`<div class="alert alert-success alert-dismissible fade show" role="alert">OIDC client updated successfully.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}

// OIDCClientDeleteConfirm returns the delete confirmation modal body for HTMX.
// GET /gui/oidc-clients/:id/delete
func (h *GUIHandler) OIDCClientDeleteConfirm(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="modal-body"><div class="alert alert-danger">OIDC service unavailable</div></div>`)
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="modal-body"><div class="alert alert-danger">Invalid client ID.</div></div>`)
		return
	}

	client, err := h.OIDCService.GetClient(id)
	if err != nil || !h.appInActiveOrganization(c, client.AppID.String()) {
		c.String(http.StatusNotFound, `<div class="modal-body"><div class="alert alert-danger">OIDC client not found.</div></div>`)
		return
	}

	c.HTML(http.StatusOK, "oidc_client_delete_confirm", oidcClientDeleteData{
		ID:       client.ID.String(),
		Name:     client.Name,
		ClientID: client.ClientID,
	})
}

// OIDCClientDelete handles deleting an OIDC client.
// DELETE /gui/oidc-clients/:id
func (h *GUIHandler) OIDCClientDelete(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Invalid client ID.</div>`)
		return
	}
	if _, ok := h.oidcClientInActiveOrganization(c, idStr); !ok {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">OIDC client not found.</div>`)
		return
	}

	if err := h.OIDCService.DeleteClient(id); err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to delete OIDC client.</div>`)
		return
	}

	c.Header("HX-Trigger", "oidcClientDeleted, oidcClientListRefresh")
	c.HTML(http.StatusOK, "oidc_client_list", oidcClientListData{
		Clients: nil,
	})
}

// OIDCClientRotateSecret rotates the client secret and returns the new secret partial.
// POST /gui/oidc-clients/:id/rotate-secret
func (h *GUIHandler) OIDCClientRotateSecret(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}

	idStr := c.Param("id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Invalid client ID.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if _, ok := h.oidcClientInActiveOrganization(c, idStr); !ok {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">OIDC client not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	client, plainSecret, err := h.OIDCService.RotateClientSecret(id)
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to rotate secret. Please try again.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.HTML(http.StatusOK, "oidc_client_secret_rotated", oidcClientSecretRotatedData{
		PlainSecret: plainSecret,
		ClientID:    client.ClientID,
	})
}

// OIDCClientFormCancel returns an empty response to clear the form container.
// GET /gui/oidc-clients/form-cancel
func (h *GUIHandler) OIDCClientFormCancel(c *gin.Context) {
	c.String(http.StatusOK, "")
}

// ============================================================
// Client metadata export/import and signing-key rotation (GUI)
// ============================================================

// OIDCExportClients handles GET /gui/oidc-clients/export?app_id=...
func (h *GUIHandler) OIDCExportClients(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}
	appID, err := uuid.Parse(c.Query("app_id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Select an application to export.</div>`)
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">Application not found.</div>`)
		return
	}
	bundle, err := h.OIDCService.ExportClients(appID)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to export OIDC clients.</div>`)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"oidc-clients-%s.json\"", appID))
	c.JSON(http.StatusOK, bundle)
}

// OIDCImportClients handles POST /gui/oidc-clients/import.
func (h *GUIHandler) OIDCImportClients(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}
	appID, err := uuid.Parse(c.PostForm("app_id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Select an application to import into.</div>`)
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">Application not found.</div>`)
		return
	}

	var bundle oidcpkg.ClientBundle
	if err := json.Unmarshal([]byte(c.PostForm("bundle")), &bundle); err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">The bundle is not valid JSON.</div>`)
		return
	}

	result, err := h.OIDCService.ImportClients(appID, &bundle, c.PostForm("dry_run") == "on")
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">`+htmltemplate.HTMLEscapeString(err.Error())+`</div>`)
		return
	}

	var b strings.Builder
	if result.DryRun {
		b.WriteString(`<div class="alert alert-info">Dry run: nothing was written.</div>`)
	} else {
		b.WriteString(`<div class="alert alert-success">Import finished.</div>`)
	}
	if len(result.Created) > 0 {
		b.WriteString(`<table class="table table-sm"><thead><tr><th>Client ID</th><th>Name</th><th>Secret</th></tr></thead><tbody>`)
		for _, client := range result.Created {
			b.WriteString(`<tr><td><code>` + htmltemplate.HTMLEscapeString(client.ClientID) + `</code></td><td>` +
				htmltemplate.HTMLEscapeString(client.Name) + `</td><td>`)
			if client.ClientSecret != "" {
				b.WriteString(`<code>` + htmltemplate.HTMLEscapeString(client.ClientSecret) + `</code> <span class="small text-danger">shown once</span>`)
			} else {
				b.WriteString(`<span class="small text-muted">public client, no secret</span>`)
			}
			b.WriteString(`</td></tr>`)
		}
		b.WriteString(`</tbody></table>`)
	}
	if len(result.Conflicts) > 0 {
		b.WriteString(`<div class="alert alert-warning mb-2">Existing clients were not overwritten:</div><table class="table table-sm"><thead><tr><th>Client ID</th><th>Name</th><th>Reason</th></tr></thead><tbody>`)
		for _, conflict := range result.Conflicts {
			b.WriteString(`<tr><td><code>` + htmltemplate.HTMLEscapeString(conflict.ClientID) + `</code></td><td>` +
				htmltemplate.HTMLEscapeString(conflict.Name) + `</td><td>` + htmltemplate.HTMLEscapeString(conflict.Reason) + `</td></tr>`)
		}
		b.WriteString(`</tbody></table>`)
	}

	c.String(http.StatusOK, b.String())
}

// OIDCRotateSigningKey handles POST /gui/oidc-clients/rotate-key.
func (h *GUIHandler) OIDCRotateSigningKey(c *gin.Context) {
	if h.OIDCService == nil {
		c.String(http.StatusServiceUnavailable, `<div class="alert alert-danger">OIDC service unavailable</div>`)
		return
	}
	appID, err := uuid.Parse(c.PostForm("app_id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Select an application to rotate.</div>`)
		return
	}
	if !h.appInActiveOrganization(c, appID.String()) {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">Application not found.</div>`)
		return
	}

	kid, retireAt, err := h.OIDCService.RotateSigningKey(appID)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to rotate the signing key.</div>`)
		return
	}

	c.String(http.StatusOK, fmt.Sprintf(
		`<div class="alert alert-success">New signing key <code>%s</code> is live. The previous key stays in the JWKS until <strong>%s</strong>, so tokens issued before the rotation keep verifying until they expire.</div>`,
		htmltemplate.HTMLEscapeString(kid), retireAt.Format(time.RFC3339)))
}
