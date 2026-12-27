package admin

import (
	"net/http"
	"net/mail"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	orgRoleAdmin = "admin"
	orgRoleOwner = "owner"

	minOrgAdminPasswordLength = 12
)

var orgAdminUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,50}$`)

func validOrgAdminRole(role string) bool {
	return role == orgRoleAdmin || role == orgRoleOwner
}

// organizationForMembershipAPI resolves the :id organization and allows either a
// super-admin key or an organisation-bound admin key targeting its own organisation.
// Org-bound keys get 404 for another organisation; a conflicting active/super-admin scope
// is rejected before any membership change.
func (h *Handler) organizationForMembershipAPI(c *gin.Context) (*models.Organization, bool) {
	var keyOrganizationID uuid.UUID
	if raw, ok := c.Get(web.ApiKeyOrganizationIDKey); ok {
		keyOrganizationID, _ = raw.(uuid.UUID)
	}
	if !h.isSuperAdminAPI(c) && keyOrganizationID == uuid.Nil {
		c.JSON(http.StatusForbidden, dto.ErrorResponse{Error: "This operation requires a super-admin API key or an organization-bound admin key"})
		return nil, false
	}
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid organization ID"})
		return nil, false
	}
	// Do not distinguish a non-existent organization from one another organization's
	// key is not allowed to touch.
	if keyOrganizationID != uuid.Nil && keyOrganizationID != orgID {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return nil, false
	}
	organization, err := h.Repo.GetOrganizationByID(orgID.String())
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization not found"})
		return nil, false
	}
	if active := activeOrganizationID(c); active != uuid.Nil && active != organization.ID {
		status := http.StatusBadRequest
		if keyOrganizationID != uuid.Nil {
			status = http.StatusNotFound
		}
		c.JSON(status, dto.ErrorResponse{Error: "organization does not match the active organization"})
		return nil, false
	}
	c.Set(web.ActiveOrganizationIDKey, organization.ID)
	c.Set(web.ActiveOrganizationNameKey, organization.Name)
	return organization, true
}

func toOrganizationAdminResponse(item OrganizationAdminItem) dto.OrganizationAdminResponse {
	return dto.OrganizationAdminResponse{
		AdminID:      item.AdminID.String(),
		Username:     item.Username,
		Email:        item.Email,
		Role:         item.Role,
		IsSuperAdmin: item.IsSuperAdmin,
		CreatedAt:    item.MembershipFrom,
	}
}

// ListOrganizationAdmins lists the admin memberships of an organization.
// @Summary List organization admins
// @Description Lists the admin memberships (owner/admin) of one organization. Requires a super-admin key or an organization-bound admin key for this organization (scope organizations:read).
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Success 200 {object} dto.ListOrganizationAdminsResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/admins [get]
func (h *Handler) ListOrganizationAdmins(c *gin.Context) {
	organization, ok := h.organizationForMembershipAPI(c)
	if !ok {
		return
	}
	admins, err := h.Repo.ListOrganizationAdmins(organization.ID.String())
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to list organization admins"})
		return
	}
	response := make([]dto.OrganizationAdminResponse, 0, len(admins))
	for _, admin := range admins {
		response = append(response, toOrganizationAdminResponse(admin))
	}
	c.JSON(http.StatusOK, dto.ListOrganizationAdminsResponse{
		OrganizationID: organization.ID.String(),
		Admins:         response,
	})
}

// CreateOrganizationAdmin adds an existing admin account to an organization, or creates
// a new non-super admin account and adds it.
// @Summary Add an organization admin
// @Description Add an existing admin (admin_id) or create a new org admin (username/email/password) and add it to the organization. Requires a super-admin key or an organization-bound admin key for this organization (scope organizations:write). Adding an existing member with the same role is idempotent.
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param request body dto.CreateOrganizationAdminRequest true "Membership data"
// @Success 201 {object} dto.OrganizationAdminResponse
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/admins [post]
func (h *Handler) CreateOrganizationAdmin(c *gin.Context) {
	organization, ok := h.organizationForMembershipAPI(c)
	if !ok {
		return
	}

	var req dto.CreateOrganizationAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	role := strings.TrimSpace(req.Role)
	if !validOrgAdminRole(role) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Role must be \"admin\" or \"owner\""})
		return
	}

	if strings.TrimSpace(req.AdminID) != "" {
		adminID, err := uuid.Parse(strings.TrimSpace(req.AdminID))
		if err != nil {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid admin_id"})
			return
		}
		account, err := h.Repo.GetAdminAccountByID(adminID.String())
		if err != nil {
			c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Admin account not found"})
			return
		}
		if account.IsSuperAdmin {
			c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Super-admins already have access to every organization"})
			return
		}
		if existing, _ := h.Repo.GetAdminOrgMembership(adminID, organization.ID); existing != nil {
			if existing.Role == role {
				c.JSON(http.StatusOK, dto.OrganizationAdminResponse{
					AdminID:      account.ID.String(),
					Username:     account.Username,
					Email:        account.Email,
					Role:         existing.Role,
					IsSuperAdmin: account.IsSuperAdmin,
					CreatedAt:    account.CreatedAt,
				})
				return
			}
			c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "Admin is already a member of this organization with a different role"})
			return
		}
		if err := h.Repo.AddOrganizationAdmin(adminID, organization.ID, role); err != nil {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to add organization admin"})
			return
		}
		c.JSON(http.StatusCreated, dto.OrganizationAdminResponse{
			AdminID:      account.ID.String(),
			Username:     account.Username,
			Email:        account.Email,
			Role:         role,
			IsSuperAdmin: account.IsSuperAdmin,
			CreatedAt:    account.CreatedAt,
		})
		return
	}

	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(req.Email)
	password := req.Password
	if username == "" || email == "" || password == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Provide admin_id, or username, email and password for a new admin"})
		return
	}
	if !orgAdminUsernamePattern.MatchString(username) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Username must be 3-50 characters: letters, digits, dot, underscore or dash"})
		return
	}
	if _, err := mail.ParseAddress(email); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid email address"})
		return
	}
	if len(password) < minOrgAdminPasswordLength {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Password must be at least 12 characters"})
		return
	}
	if existing, _ := h.Repo.FindAdminAccountByIdentifier(username); existing != nil {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "An admin with this username already exists"})
		return
	}
	if existing, _ := h.Repo.FindAdminAccountByIdentifier(email); existing != nil {
		c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "An admin with this email already exists"})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create admin account"})
		return
	}
	account, err := h.Repo.CreateOrgAdminAccount(username, email, string(hash), organization.ID, role)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to create admin account"})
		return
	}
	c.JSON(http.StatusCreated, dto.OrganizationAdminResponse{
		AdminID:      account.ID.String(),
		Username:     account.Username,
		Email:        account.Email,
		Role:         role,
		IsSuperAdmin: false,
		CreatedAt:    account.CreatedAt,
	})
}

// UpdateOrganizationAdmin changes an admin membership role.
// @Summary Change an organization admin role
// @Description Change an admin membership between owner and admin. The last owner cannot be demoted. Requires a super-admin key or an organization-bound admin key for this organization (scope organizations:write).
// @Tags Admin
// @Accept json
// @Produce json
// @Param id path string true "Organization ID"
// @Param admin_id path string true "Admin Account ID"
// @Param request body dto.UpdateOrganizationAdminRequest true "Role"
// @Success 200 {object} map[string]string
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/admins/{admin_id} [put]
func (h *Handler) UpdateOrganizationAdmin(c *gin.Context) {
	organization, ok := h.organizationForMembershipAPI(c)
	if !ok {
		return
	}
	adminID, err := uuid.Parse(c.Param("admin_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid admin_id"})
		return
	}
	membership, err := h.Repo.GetAdminOrgMembership(adminID, organization.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load admin membership"})
		return
	}
	if membership == nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "Organization admin not found"})
		return
	}
	var req dto.UpdateOrganizationAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: err.Error()})
		return
	}
	role := strings.TrimSpace(req.Role)
	if !validOrgAdminRole(role) {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Role must be \"admin\" or \"owner\""})
		return
	}
	if membership.Role == orgRoleOwner && role != orgRoleOwner {
		owners, err := h.Repo.CountOrganizationOwners(organization.ID.String())
		if err != nil {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update admin membership"})
			return
		}
		if owners <= 1 {
			c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "Cannot demote the last owner of the organization"})
			return
		}
	}
	if err := h.Repo.UpdateOrganizationAdminRole(adminID, organization.ID, role); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to update admin membership"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Organization admin role updated"})
}

// DeleteOrganizationAdmin removes an admin from an organization.
// @Summary Remove an organization admin
// @Description Remove an admin membership. The last owner cannot be removed. Removing an already-absent membership is idempotent (204). Requires a super-admin key or an organization-bound admin key for this organization (scope organizations:write).
// @Tags Admin
// @Produce json
// @Param id path string true "Organization ID"
// @Param admin_id path string true "Admin Account ID"
// @Success 204
// @Failure 400 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 409 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Security AdminApiKey
// @Router /admin/organizations/{id}/admins/{admin_id} [delete]
func (h *Handler) DeleteOrganizationAdmin(c *gin.Context) {
	organization, ok := h.organizationForMembershipAPI(c)
	if !ok {
		return
	}
	adminID, err := uuid.Parse(c.Param("admin_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid admin_id"})
		return
	}
	membership, err := h.Repo.GetAdminOrgMembership(adminID, organization.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load admin membership"})
		return
	}
	if membership == nil {
		// Idempotent removal: removing an already-absent membership succeeds.
		c.Status(http.StatusNoContent)
		return
	}
	if membership.Role == orgRoleOwner {
		owners, err := h.Repo.CountOrganizationOwners(organization.ID.String())
		if err != nil {
			c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove admin membership"})
			return
		}
		if owners <= 1 {
			c.JSON(http.StatusConflict, dto.ErrorResponse{Error: "Cannot remove the last owner of the organization"})
			return
		}
	}
	if err := h.Repo.RemoveOrganizationAdmin(adminID, organization.ID); err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to remove admin membership"})
		return
	}
	c.Status(http.StatusNoContent)
}
