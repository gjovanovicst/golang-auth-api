package dto

import (
	"time"

	"github.com/google/uuid"
)

// ProfileExportResponse is the self-service data export returned by GET /profile/export.
// It carries the caller's own data only and never includes secrets: no password hashes,
// TOTP secrets, recovery codes, refresh/access tokens, passkey credential material or
// API keys.
type ProfileExportResponse struct {
	ExportedAt      time.Time                     `json:"exported_at"`
	Profile         ProfileExportProfile          `json:"profile"`
	TwoFA           ProfileExportTwoFA            `json:"two_fa"`
	SocialAccounts  []ProfileExportSocialAccount  `json:"social_accounts"`
	Passkeys        []ProfileExportPasskey        `json:"passkeys"`
	Memberships     []ProfileExportMembership     `json:"memberships"`
	TeamMemberships []ProfileExportTeamMembership `json:"team_memberships"`
	Roles           []ProfileExportRole           `json:"roles"`
	Sessions        []ProfileExportSession        `json:"sessions"`
}

// ProfileExportMembership is a direct application membership of the org identity.
type ProfileExportMembership struct {
	AppID     uuid.UUID `json:"app_id"`
	AppName   string    `json:"app_name"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// ProfileExportTeamMembership is an organisation team the identity belongs to.
type ProfileExportTeamMembership struct {
	TeamID   uuid.UUID `json:"team_id"`
	TeamName string    `json:"team_name"`
	AddedAt  time.Time `json:"added_at"`
}

// ProfileExportProfile is the account record.
type ProfileExportProfile struct {
	ID                  uuid.UUID  `json:"id"`
	OrganizationID      uuid.UUID  `json:"organization_id"`
	Email               string     `json:"email"`
	EmailVerified       bool       `json:"email_verified"`
	Name                string     `json:"name"`
	FirstName           string     `json:"first_name"`
	LastName            string     `json:"last_name"`
	ProfilePicture      string     `json:"profile_picture"`
	Locale              string     `json:"locale"`
	IsActive            bool       `json:"is_active"`
	PhoneNumber         string     `json:"phone_number,omitempty"`
	PhoneVerified       bool       `json:"phone_verified"`
	BackupEmail         string     `json:"backup_email,omitempty"`
	BackupEmailVerified bool       `json:"backup_email_verified"`
	PasswordChangedAt   *time.Time `json:"password_changed_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// ProfileExportTwoFA is the 2FA status without any secret material.
type ProfileExportTwoFA struct {
	Enabled             bool   `json:"enabled"`
	Method              string `json:"method"`
	BackupEmailSet      bool   `json:"backup_email_set"`
	BackupEmailVerified bool   `json:"backup_email_verified"`
	TrustedDeviceCount  int64  `json:"trusted_device_count"`
}

// ProfileExportSocialAccount is one linked identity provider.
type ProfileExportSocialAccount struct {
	Provider string    `json:"provider"`
	Email    string    `json:"email"`
	Name     string    `json:"name"`
	LinkedAt time.Time `json:"linked_at"`
}

// ProfileExportPasskey is passkey metadata (no credential id or public key).
type ProfileExportPasskey struct {
	Name       string     `json:"name"`
	Transports string     `json:"transports"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// ProfileExportRole is a role assignment in one application.
type ProfileExportRole struct {
	AppID      uuid.UUID `json:"app_id"`
	AppName    string    `json:"app_name"`
	Role       string    `json:"role"`
	AssignedAt time.Time `json:"assigned_at"`
}

// ProfileExportSession is active-session metadata (no session id, no tokens).
type ProfileExportSession struct {
	IPAddress  string `json:"ip_address"`
	UserAgent  string `json:"user_agent"`
	CreatedAt  string `json:"created_at"`
	LastActive string `json:"last_active"`
}
