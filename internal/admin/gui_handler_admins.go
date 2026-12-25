package admin

import (
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// AdminsPage renders the organization admin management page.
// GET /gui/admins
func (h *GUIHandler) AdminsPage(c *gin.Context) {
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "admins",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
		Data: gin.H{
			"ActiveOrgName": activeOrganizationName(c),
			"ActiveOrgID":   guiActiveOrganizationID(c),
			"CanManage":     h.guiCanManageAdmins(c),
		},
	}
	c.HTML(http.StatusOK, "admins", data)
}

// adminManagementOrganization resolves the active organization and checks the owner/super
// permission for the admin management handlers.
func (h *GUIHandler) adminManagementOrganization(c *gin.Context) (*models.Organization, bool) {
	if !h.guiCanManageAdmins(c) {
		c.String(http.StatusForbidden,
			`<div class="alert alert-danger">Only organization owners and super-admins can manage admins.</div>`)
		return nil, false
	}
	organization, err := h.Repo.GetOrganizationByID(guiActiveOrganizationID(c))
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger">Failed to load the active organization.</div>`)
		return nil, false
	}
	return organization, true
}

// AdminList renders the organization membership table partial.
// GET /gui/admins/list
func (h *GUIHandler) AdminList(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}
	admins, err := h.Repo.ListOrganizationAdmins(organization.ID.String())
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger">Failed to load organization admins.</div>`)
		return
	}
	c.HTML(http.StatusOK, "org_admin_list", gin.H{
		"Admins":         admins,
		"CurrentAdminID": getAdminID(c),
		"Organization":   organization,
	})
}

// AdminCreateForm renders the create-new-admin form partial.
// GET /gui/admins/new
func (h *GUIHandler) AdminCreateForm(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}
	c.HTML(http.StatusOK, "org_admin_form", gin.H{
		"Organization": organization,
		"CSRFToken":    getCSRFToken(c),
	})
}

// AdminFormCancel clears the admin create/add form container.
// GET /gui/admins/form-cancel
func (h *GUIHandler) AdminFormCancel(c *gin.Context) {
	c.String(http.StatusOK, "")
}

// AdminAddForm renders the add-existing-admin form partial.
// GET /gui/admins/add
func (h *GUIHandler) AdminAddForm(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}
	c.HTML(http.StatusOK, "org_admin_add_form", gin.H{
		"Organization": organization,
		"CSRFToken":    getCSRFToken(c),
	})
}

// AdminCreate creates a new non-super admin account and adds it to the active organization.
// POST /gui/admins
func (h *GUIHandler) AdminCreate(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}

	username := strings.TrimSpace(c.PostForm("username"))
	email := strings.TrimSpace(c.PostForm("email"))
	password := c.PostForm("password")
	role := strings.TrimSpace(c.PostForm("role"))

	fail := func(msg string) {
		c.HTML(http.StatusBadRequest, "org_admin_form", gin.H{
			"Organization": organization,
			"CSRFToken":    getCSRFToken(c),
			"Error":        msg,
			"Username":     username,
			"Email":        email,
			"Role":         role,
		})
	}
	if !validOrgAdminRole(role) {
		fail("Role must be admin or owner")
		return
	}
	if !orgAdminUsernamePattern.MatchString(username) {
		fail("Username must be 3-50 characters: letters, digits, dot, underscore or dash")
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		fail("Invalid email address")
		return
	}
	if len(password) < minOrgAdminPasswordLength {
		fail("Password must be at least 12 characters")
		return
	}
	if existing, _ := h.Repo.FindAdminAccountByIdentifier(username); existing != nil {
		fail("An admin with this username already exists")
		return
	}
	if existing, _ := h.Repo.FindAdminAccountByIdentifier(email); existing != nil {
		fail("An admin with this email already exists")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		fail("Failed to create admin account")
		return
	}
	account, err := h.Repo.CreateOrgAdminAccount(username, email, string(hash), organization.ID, role)
	if err != nil {
		fail("Failed to create admin account")
		return
	}

	c.Header("HX-Trigger", "adminListRefresh")
	c.String(http.StatusOK, fmt.Sprintf(
		`<div class="alert alert-success alert-dismissible fade show" role="alert">Admin <strong>%s</strong> created and added to <strong>%s</strong> as <strong>%s</strong>. Share the initial password securely.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`,
		escapeHTML(account.Username), escapeHTML(organization.Name), escapeHTML(role)))
}

// AdminAdd adds an existing admin account (by username or email) to the active organization.
// POST /gui/admins/add
func (h *GUIHandler) AdminAdd(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}
	identifier := strings.TrimSpace(c.PostForm("identifier"))
	role := strings.TrimSpace(c.PostForm("role"))
	fail := func(msg string) {
		c.HTML(http.StatusBadRequest, "org_admin_add_form", gin.H{
			"Organization": organization,
			"CSRFToken":    getCSRFToken(c),
			"Error":        msg,
			"Identifier":   identifier,
			"Role":         role,
		})
	}
	if !validOrgAdminRole(role) {
		fail("Role must be admin or owner")
		return
	}
	if identifier == "" {
		fail("Enter the admin's username or email")
		return
	}
	account, err := h.Repo.FindAdminAccountByIdentifier(identifier)
	if err != nil {
		fail("Admin account not found")
		return
	}
	if account.IsSuperAdmin {
		fail("Super-admins already have access to every organization")
		return
	}
	if existing, _ := h.Repo.GetAdminOrgMembership(account.ID, organization.ID); existing != nil {
		fail("This admin is already a member of the organization")
		return
	}
	if err := h.Repo.AddOrganizationAdmin(account.ID, organization.ID, role); err != nil {
		fail("Failed to add admin to the organization")
		return
	}
	c.Header("HX-Trigger", "adminListRefresh")
	c.String(http.StatusOK, fmt.Sprintf(
		`<div class="alert alert-success alert-dismissible fade show" role="alert">Admin <strong>%s</strong> added to <strong>%s</strong> as <strong>%s</strong>.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`,
		escapeHTML(account.Username), escapeHTML(organization.Name), escapeHTML(role)))
}

// AdminUpdateRole changes an organization membership role.
// PUT /gui/admins/:admin_id/role
func (h *GUIHandler) AdminUpdateRole(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}
	adminID, err := uuid.Parse(c.Param("admin_id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Invalid admin ID.</div>`)
		return
	}
	role := strings.TrimSpace(c.PostForm("role"))
	if !validOrgAdminRole(role) {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Role must be admin or owner.</div>`)
		return
	}
	membership, err := h.Repo.GetAdminOrgMembership(adminID, organization.ID)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load admin membership.</div>`)
		return
	}
	if membership == nil {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">Organization admin not found.</div>`)
		return
	}
	if membership.Role == orgRoleOwner && role != orgRoleOwner {
		owners, err := h.Repo.CountOrganizationOwners(organization.ID.String())
		if err != nil {
			c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to update admin role.</div>`)
			return
		}
		if owners <= 1 {
			c.String(http.StatusConflict, `<div class="alert alert-danger">Cannot demote the last owner of the organization.</div>`)
			return
		}
	}
	if err := h.Repo.UpdateOrganizationAdminRole(adminID, organization.ID, role); err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to update admin role.</div>`)
		return
	}
	c.Header("HX-Trigger", "adminListRefresh")
	c.String(http.StatusOK, `<div class="alert alert-success alert-dismissible fade show" role="alert">Admin role updated.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}

// AdminRemove removes an admin's membership from the active organization.
// DELETE /gui/admins/:admin_id
func (h *GUIHandler) AdminRemove(c *gin.Context) {
	organization, ok := h.adminManagementOrganization(c)
	if !ok {
		return
	}
	adminID, err := uuid.Parse(c.Param("admin_id"))
	if err != nil {
		c.String(http.StatusBadRequest, `<div class="alert alert-danger">Invalid admin ID.</div>`)
		return
	}
	membership, err := h.Repo.GetAdminOrgMembership(adminID, organization.ID)
	if err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to load admin membership.</div>`)
		return
	}
	if membership == nil {
		c.String(http.StatusNotFound, `<div class="alert alert-danger">Organization admin not found.</div>`)
		return
	}
	if membership.Role == orgRoleOwner {
		owners, err := h.Repo.CountOrganizationOwners(organization.ID.String())
		if err != nil {
			c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to remove admin.</div>`)
			return
		}
		if owners <= 1 {
			c.String(http.StatusConflict, `<div class="alert alert-danger">Cannot remove the last owner of the organization.</div>`)
			return
		}
	}
	if err := h.Repo.RemoveOrganizationAdmin(adminID, organization.ID); err != nil {
		c.String(http.StatusInternalServerError, `<div class="alert alert-danger">Failed to remove admin.</div>`)
		return
	}
	c.Header("HX-Trigger", "adminListRefresh")
	c.String(http.StatusOK, `<div class="alert alert-success alert-dismissible fade show" role="alert">Admin removed from the organization.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}
