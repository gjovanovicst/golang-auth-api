package admin

import (
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// OrgSwitcher renders the active-organization selector shown in the sidebar on every
// authenticated admin page. Changing the select sets the gui_active_org cookie and reloads
// the page; the server validates the value on every request.
// GET /gui/org-switcher
func (h *GUIHandler) OrgSwitcher(c *gin.Context) {
	var organizations []models.Organization
	var err error
	isSuperAdmin := h.guiIsSuperAdmin(c)
	if isSuperAdmin {
		organizations, err = h.Repo.ListAllOrganizations()
	} else {
		adminID, parseErr := uuid.Parse(getAdminID(c))
		if parseErr != nil {
			c.String(http.StatusForbidden,
				`<div class="alert alert-danger small">No organization membership.</div>`)
			return
		}
		organizations, err = h.Repo.ListOrganizationsForAdmin(adminID)
	}
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger small">Failed to load organizations.</div>`)
		return
	}

	role := ""
	if !isSuperAdmin {
		if adminID, parseErr := uuid.Parse(getAdminID(c)); parseErr == nil {
			if activeID, idErr := uuid.Parse(guiActiveOrganizationID(c)); idErr == nil {
				if membership, membershipErr := h.Repo.GetAdminOrgMembership(adminID, activeID); membershipErr == nil && membership != nil {
					role = membership.Role
				}
			}
		}
	}

	type switcherData struct {
		Organizations          []models.Organization
		ActiveOrganizationID   string
		ActiveOrganizationName string
		IsSuperAdmin           bool
		Role                   string
	}
	c.HTML(http.StatusOK, "org_switcher", switcherData{
		Organizations:          organizations,
		ActiveOrganizationID:   guiActiveOrganizationID(c),
		ActiveOrganizationName: activeOrganizationName(c),
		IsSuperAdmin:           isSuperAdmin,
		Role:                   role,
	})
}

// OrganizationPage renders the organisations management page.
// GET /gui/organizations
func (h *GUIHandler) OrganizationPage(c *gin.Context) {
	data := web.TemplateData{
		Theme:         web.GetTheme(c),
		ActivePage:    "organizations",
		AdminUsername: getAdminUsername(c),
		AdminID:       getAdminID(c),
		CSRFToken:     getCSRFToken(c),
	}
	c.HTML(http.StatusOK, "organizations", data)
}

// organizationListData is the template data for the organisation table fragment and for
// the refreshed list returned after a delete.
type organizationListData struct {
	Organizations []OrganizationListItem
	Page          int
	TotalPages    int
	Total         int64
}

func (h *GUIHandler) renderOrganizationList(c *gin.Context, page int) bool {
	if page < 1 {
		page = 1
	}
	pageSize := 10
	organizations, total, err := h.Repo.ListOrganizationsWithTenantCount(page, pageSize)
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger">Failed to load organizations.</div>`)
		return false
	}
	c.HTML(http.StatusOK, "organization_list", organizationListData{
		Organizations: organizations,
		Page:          page,
		TotalPages:    int(math.Ceil(float64(total) / float64(pageSize))),
		Total:         total,
	})
	return true
}

// OrganizationList returns the organisation table HTML fragment for HTMX.
// GET /gui/organizations/list
func (h *GUIHandler) OrganizationList(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	h.renderOrganizationList(c, page)
}

// OrganizationCreateForm returns the empty create form HTML fragment for HTMX.
// GET /gui/organizations/new
func (h *GUIHandler) OrganizationCreateForm(c *gin.Context) {
	type formData struct {
		ID          string
		Name        string
		Description string
	}
	c.HTML(http.StatusOK, "organization_form", formData{})
}

// OrganizationCreate handles creating a new organisation.
// POST /gui/organizations
func (h *GUIHandler) OrganizationCreate(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Organization name is required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	organization := &models.Organization{
		Name:        name,
		Description: strings.TrimSpace(c.PostForm("description")),
	}
	if err := h.Repo.CreateOrganization(organization); err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to create organization. Please try again.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.Header("HX-Trigger", "organizationListRefresh")
	c.String(http.StatusOK,
		`<div class="alert alert-success alert-dismissible fade show" role="alert">Organization created successfully.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}

// OrganizationEditForm returns the pre-filled edit form HTML fragment for HTMX.
// GET /gui/organizations/:id/edit
func (h *GUIHandler) OrganizationEditForm(c *gin.Context) {
	organization, err := h.Repo.GetOrganizationByID(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Organization not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	type formData struct {
		ID          string
		Name        string
		Description string
	}
	c.HTML(http.StatusOK, "organization_form", formData{
		ID:          organization.ID.String(),
		Name:        organization.Name,
		Description: organization.Description,
	})
}

// OrganizationUpdate handles updating an organisation.
// PUT /gui/organizations/:id
func (h *GUIHandler) OrganizationUpdate(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		c.String(http.StatusBadRequest,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Organization name is required.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	if _, err := h.Repo.GetOrganizationByID(c.Param("id")); err != nil {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Organization not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if err := h.Repo.UpdateOrganization(c.Param("id"), name, strings.TrimSpace(c.PostForm("description"))); err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Failed to update organization. Please try again.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}

	c.Header("HX-Trigger", "organizationListRefresh")
	c.String(http.StatusOK,
		`<div class="alert alert-success alert-dismissible fade show" role="alert">Organization updated successfully.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
}

// OrganizationDeleteConfirm returns the delete confirmation modal body for HTMX.
// GET /gui/organizations/:id/delete
func (h *GUIHandler) OrganizationDeleteConfirm(c *gin.Context) {
	organization, err := h.Repo.GetOrganizationByID(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound,
			`<div class="modal-body"><div class="alert alert-danger">Organization not found.</div></div>`)
		return
	}
	tenantCount, err := h.Repo.CountTenantsByOrganization(organization.ID.String())
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="modal-body"><div class="alert alert-danger">Failed to load organization.</div></div>`)
		return
	}

	type deleteData struct {
		ID          string
		Name        string
		TenantCount int64
	}
	c.HTML(http.StatusOK, "organization_delete_confirm", deleteData{
		ID:          organization.ID.String(),
		Name:        organization.Name,
		TenantCount: tenantCount,
	})
}

// OrganizationDelete handles deleting an organisation that owns no tenants.
// DELETE /gui/organizations/:id
func (h *GUIHandler) OrganizationDelete(c *gin.Context) {
	organization, err := h.Repo.GetOrganizationByID(c.Param("id"))
	if err != nil {
		c.String(http.StatusNotFound,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">Organization not found.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	tenantCount, err := h.Repo.CountTenantsByOrganization(organization.ID.String())
	if err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger">Failed to delete organization.</div>`)
		return
	}
	if tenantCount > 0 {
		c.String(http.StatusConflict,
			`<div class="alert alert-danger alert-dismissible fade show" role="alert">This organization still owns tenants. Move or delete them before deleting the organization.<button type="button" class="btn-close" data-bs-dismiss="alert"></button></div>`)
		return
	}
	if err := h.Repo.DeleteOrganization(organization.ID.String()); err != nil {
		c.String(http.StatusInternalServerError,
			`<div class="alert alert-danger">Failed to delete organization.</div>`)
		return
	}

	c.Header("HX-Trigger", "organizationDeleted")
	h.renderOrganizationList(c, 1)
}

// OrganizationFormCancel returns an empty response to clear the form container.
// GET /gui/organizations/form-cancel
func (h *GUIHandler) OrganizationFormCancel(c *gin.Context) {
	c.String(http.StatusOK, "")
}
