package authadmin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// Organization is a top-level organisation that owns tenants.
type Organization struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	TenantCount int64  `json:"tenant_count"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

// OrganizationList is a paginated organisation list.
type OrganizationList struct {
	Data       []Organization `json:"data"`
	Total      int64          `json:"total"`
	Page       int            `json:"page"`
	PageSize   int            `json:"page_size"`
	TotalPages int64          `json:"total_pages"`
}

// CreateOrganizationRequest creates an organisation.
type CreateOrganizationRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// UpdateOrganizationRequest replaces an organisation's name and description.
type UpdateOrganizationRequest struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// OrganizationAdmin is an admin account's membership in an organisation.
type OrganizationAdmin struct {
	AdminID      string `json:"admin_id"`
	Username     string `json:"username"`
	Email        string `json:"email"`
	Role         string `json:"role"`
	IsSuperAdmin bool   `json:"is_super_admin"`
	CreatedAt    string `json:"created_at"`
}

// OrganizationAdminList wraps organisation admin memberships.
type OrganizationAdminList struct {
	OrganizationID string              `json:"organization_id"`
	Admins         []OrganizationAdmin `json:"admins"`
}

// CreateOrganizationAdminRequest adds an existing admin (AdminID) or creates a new
// non-super-admin account from Username/Email/Password and adds it.
type CreateOrganizationAdminRequest struct {
	AdminID  string `json:"admin_id,omitempty"`
	Username string `json:"username,omitempty"`
	Email    string `json:"email,omitempty"`
	Password string `json:"password,omitempty"`
	Role     string `json:"role"`
}

// UpdateOrganizationAdminRequest changes an admin membership role.
type UpdateOrganizationAdminRequest struct {
	Role string `json:"role"`
}

// CreateOrganization creates a top-level organisation. Requires a super-admin key.
func (c *Client) CreateOrganization(ctx context.Context, req CreateOrganizationRequest) (*Organization, error) {
	var response Organization
	if err := c.request(ctx, http.MethodPost, "/admin/organizations", nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ListOrganizations lists organisations with pagination. Requires a super-admin key.
func (c *Client) ListOrganizations(ctx context.Context, opts ListOptions) (*OrganizationList, error) {
	var response OrganizationList
	if err := c.request(ctx, http.MethodGet, "/admin/organizations", opts.query(true), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetOrganization retrieves one organisation.
func (c *Client) GetOrganization(ctx context.Context, organizationID string) (*Organization, error) {
	var response Organization
	path := "/admin/organizations/" + url.PathEscape(organizationID)
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// UpdateOrganization replaces an organisation's name and description.
func (c *Client) UpdateOrganization(
	ctx context.Context,
	organizationID string,
	req UpdateOrganizationRequest,
) (*Organization, error) {
	var response Organization
	path := "/admin/organizations/" + url.PathEscape(organizationID)
	if err := c.request(ctx, http.MethodPut, path, nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// DeleteOrganization deletes an organisation that no longer owns tenants.
func (c *Client) DeleteOrganization(ctx context.Context, organizationID string) error {
	path := "/admin/organizations/" + url.PathEscape(organizationID)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// ListOrganizationAdmins lists admin memberships of one organisation.
func (c *Client) ListOrganizationAdmins(ctx context.Context, organizationID string) (*OrganizationAdminList, error) {
	var response OrganizationAdminList
	path := fmt.Sprintf("/admin/organizations/%s/admins", url.PathEscape(organizationID))
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateOrganizationAdmin adds an admin membership or creates a new org admin account.
func (c *Client) CreateOrganizationAdmin(
	ctx context.Context,
	organizationID string,
	req CreateOrganizationAdminRequest,
) (*OrganizationAdmin, error) {
	var response OrganizationAdmin
	path := fmt.Sprintf("/admin/organizations/%s/admins", url.PathEscape(organizationID))
	if err := c.request(ctx, http.MethodPost, path, nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// UpdateOrganizationAdmin changes an organisation admin membership role.
func (c *Client) UpdateOrganizationAdmin(
	ctx context.Context,
	organizationID string,
	adminID string,
	req UpdateOrganizationAdminRequest,
) error {
	path := fmt.Sprintf(
		"/admin/organizations/%s/admins/%s",
		url.PathEscape(organizationID),
		url.PathEscape(adminID),
	)
	return c.request(ctx, http.MethodPut, path, nil, req, nil)
}

// DeleteOrganizationAdmin removes an organisation admin membership.
func (c *Client) DeleteOrganizationAdmin(ctx context.Context, organizationID, adminID string) error {
	path := fmt.Sprintf(
		"/admin/organizations/%s/admins/%s",
		url.PathEscape(organizationID),
		url.PathEscape(adminID),
	)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}
