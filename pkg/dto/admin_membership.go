package dto

import "time"

// OrganizationAdminResponse is an admin account's membership in an organization.
type OrganizationAdminResponse struct {
	AdminID      string    `json:"admin_id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	Role         string    `json:"role"`
	IsSuperAdmin bool      `json:"is_super_admin"`
	CreatedAt    time.Time `json:"created_at"`
}

// ListOrganizationAdminsResponse lists the admin memberships of one organization.
type ListOrganizationAdminsResponse struct {
	OrganizationID string                      `json:"organization_id"`
	Admins         []OrganizationAdminResponse `json:"admins"`
}

// CreateOrganizationAdminRequest adds an admin membership to an organization. Either
// AdminID (an existing admin account) or Username/Email/Password (create a new non-super
// admin account and add it) must be provided.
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

// AdminAccountResponse is a newly created admin account (without credentials).
type AdminAccountResponse struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	Email        string    `json:"email"`
	IsSuperAdmin bool      `json:"is_super_admin"`
	CreatedAt    time.Time `json:"created_at"`
}
