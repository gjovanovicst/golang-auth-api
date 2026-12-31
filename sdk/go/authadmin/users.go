package authadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
)

// UserExportItem is one user in a JSON export (secrets are not included by the API).
type UserExportItem struct {
	ID              string `json:"id"`
	AppID           string `json:"app_id"`
	Email           string `json:"email"`
	Name            string `json:"name"`
	FirstName       string `json:"first_name"`
	LastName        string `json:"last_name"`
	Locale          string `json:"locale"`
	EmailVerified   bool   `json:"email_verified"`
	IsActive        bool   `json:"is_active"`
	TwoFAEnabled    bool   `json:"two_fa_enabled"`
	TwoFAMethod     string `json:"two_fa_method"`
	SocialProviders string `json:"social_providers"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// UserExportQuery selects the user export format and optional filters.
type UserExportQuery struct {
	Format string // "json" or "csv"; empty defaults to CSV
	AppID  string
	Search string
}

// UserExportResult is a decoded JSON or raw CSV user export.
type UserExportResult struct {
	Format      string
	ContentType string
	Truncated   bool
	Count       int
	ExportedAt  string
	Data        []UserExportItem
	CSV         string
}

// UserImportRowError describes one rejected import row.
type UserImportRowError struct {
	Row   int    `json:"row"`
	Email string `json:"email"`
	Error string `json:"error"`
}

// UserImportResult reports a bulk import outcome.
type UserImportResult struct {
	Total    int                  `json:"total"`
	Imported int                  `json:"imported"`
	Skipped  int                  `json:"skipped"`
	Errors   []UserImportRowError `json:"errors,omitempty"`
}

// UserAppMembership is a direct application membership of an organisation user.
type UserAppMembership struct {
	AppID     string `json:"app_id"`
	AppName   string `json:"app_name"`
	Source    string `json:"source"`
	CreatedAt string `json:"created_at"`
}

// UserTeamAccess is application access inherited through a team role grant.
type UserTeamAccess struct {
	AppID    string `json:"app_id"`
	AppName  string `json:"app_name"`
	TeamID   string `json:"team_id"`
	TeamName string `json:"team_name"`
	RoleID   string `json:"role_id"`
	RoleName string `json:"role_name"`
}

// UserMemberships lists direct memberships and team-derived application access.
type UserMemberships struct {
	UserID      string              `json:"user_id"`
	Memberships []UserAppMembership `json:"memberships"`
	TeamAccess  []UserTeamAccess    `json:"team_access"`
}

// AddUserMembershipRequest grants a user direct access to an application.
type AddUserMembershipRequest struct {
	AppID string `json:"app_id"`
}

// TrustedDevice is a remembered 2FA device.
type TrustedDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	UserAgent  string `json:"user_agent,omitempty"`
	IPAddress  string `json:"ip_address,omitempty"`
	LastUsedAt string `json:"last_used_at"`
	ExpiresAt  string `json:"expires_at"`
	CreatedAt  string `json:"created_at"`
}

// TrustedDeviceList wraps trusted devices.
type TrustedDeviceList struct {
	Devices []TrustedDevice `json:"devices"`
}

// ExportUsers downloads users for an application as JSON or CSV.
func (c *Client) ExportUsers(ctx context.Context, query UserExportQuery) (*UserExportResult, error) {
	format := query.Format
	if format == "" {
		format = "csv"
	}
	values := url.Values{}
	values.Set("format", format)
	if query.AppID != "" {
		values.Set("app_id", query.AppID)
	}
	if query.Search != "" {
		values.Set("search", query.Search)
	}
	response, err := c.send(ctx, http.MethodGet, "/admin/users/export", values, nil, "")
	if err != nil {
		return nil, err
	}
	result := &UserExportResult{
		Format:      format,
		ContentType: response.header.Get("Content-Type"),
		Truncated:   response.header.Get("X-Export-Truncated") == "true",
	}
	if format == "json" {
		var payload struct {
			Data       []UserExportItem `json:"data"`
			Count      int              `json:"count"`
			Truncated  bool             `json:"truncated"`
			ExportedAt string           `json:"exported_at"`
		}
		if err := json.Unmarshal(response.body, &payload); err != nil {
			return nil, fmt.Errorf("authadmin: decode user export: %w", err)
		}
		result.Data = payload.Data
		result.Count = payload.Count
		result.Truncated = payload.Truncated
		result.ExportedAt = payload.ExportedAt
		return result, nil
	}
	result.CSV = string(response.body)
	result.Truncated = response.header.Get("X-Export-Truncated") == "true"
	return result, nil
}

// ImportUsers uploads a CSV or JSON user file. The file extension selects the parser.
func (c *Client) ImportUsers(ctx context.Context, appID, filename string, content []byte) (*UserImportResult, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	file, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return nil, fmt.Errorf("authadmin: create import form: %w", err)
	}
	if _, err := file.Write(content); err != nil {
		return nil, fmt.Errorf("authadmin: write import file: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("authadmin: close import form: %w", err)
	}
	values := url.Values{}
	values.Set("app_id", appID)
	response, err := c.send(
		ctx,
		http.MethodPost,
		"/admin/users/import",
		values,
		&buffer,
		writer.FormDataContentType(),
	)
	if err != nil {
		return nil, err
	}
	var result UserImportResult
	if err := json.Unmarshal(response.body, &result); err != nil {
		return nil, fmt.Errorf("authadmin: decode user import: %w", err)
	}
	return &result, nil
}

// ListUserMemberships lists direct and team-derived application access for a user.
func (c *Client) ListUserMemberships(ctx context.Context, userID string) (*UserMemberships, error) {
	var response UserMemberships
	path := fmt.Sprintf("/admin/users/%s/memberships", url.PathEscape(userID))
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// AddUserMembership grants an existing organisation user access to an application.
func (c *Client) AddUserMembership(ctx context.Context, userID string, req AddUserMembershipRequest) error {
	path := fmt.Sprintf("/admin/users/%s/memberships", url.PathEscape(userID))
	return c.request(ctx, http.MethodPost, path, nil, req, nil)
}

// RemoveUserMembership revokes a direct application membership for a user.
func (c *Client) RemoveUserMembership(ctx context.Context, userID, appID string) error {
	path := fmt.Sprintf(
		"/admin/users/%s/memberships/%s",
		url.PathEscape(userID),
		url.PathEscape(appID),
	)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// ListUserTrustedDevices lists all trusted devices of a user across applications.
func (c *Client) ListUserTrustedDevices(ctx context.Context, userID string) (*TrustedDeviceList, error) {
	var response TrustedDeviceList
	path := fmt.Sprintf("/admin/users/%s/trusted-devices", url.PathEscape(userID))
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// RevokeUserTrustedDevice revokes one trusted device of a user.
func (c *Client) RevokeUserTrustedDevice(ctx context.Context, userID, deviceID string) error {
	path := fmt.Sprintf(
		"/admin/users/%s/trusted-devices/%s",
		url.PathEscape(userID),
		url.PathEscape(deviceID),
	)
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}

// RevokeAllUserTrustedDevices revokes every trusted device of a user.
func (c *Client) RevokeAllUserTrustedDevices(ctx context.Context, userID string) error {
	path := fmt.Sprintf("/admin/users/%s/trusted-devices", url.PathEscape(userID))
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil)
}
