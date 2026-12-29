package authapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// ProfileUpdate is the optional field set accepted by PUT /profile. Omitted fields are
// left unchanged by the API.
type ProfileUpdate struct {
	Name           string `json:"name,omitempty"`
	FirstName      string `json:"first_name,omitempty"`
	LastName       string `json:"last_name,omitempty"`
	ProfilePicture string `json:"profile_picture,omitempty"`
	Locale         string `json:"locale,omitempty"`
}

// SocialAccount is a linked OAuth provider account.
type SocialAccount struct {
	ID             string `json:"id"`
	Provider       string `json:"provider"`
	ProviderUserID string `json:"provider_user_id"`
	Email          string `json:"email,omitempty"`
	Name           string `json:"name,omitempty"`
	FirstName      string `json:"first_name,omitempty"`
	LastName       string `json:"last_name,omitempty"`
	ProfilePicture string `json:"profile_picture,omitempty"`
	Username       string `json:"username,omitempty"`
	Locale         string `json:"locale,omitempty"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// UpdateProfile changes the authenticated user's profile fields and returns the updated
// profile. Fields not set in update are omitted from the request.
func (c *Client) UpdateProfile(ctx context.Context, update ProfileUpdate) (*User, error) {
	var user User
	if err := c.doAuth(ctx, request{method: http.MethodPut, path: "/profile", body: update}, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

// UpdateEmail requests an email address change. The API re-verifies the new address and
// requires the current password.
func (c *Client) UpdateEmail(ctx context.Context, email, password string) error {
	return c.doAuth(ctx, request{
		method: http.MethodPut,
		path:   "/profile/email",
		body:   map[string]string{"email": email, "password": password},
	}, nil)
}

// UpdatePassword changes the password after verifying the current one. The API revokes
// other sessions as part of the change.
func (c *Client) UpdatePassword(ctx context.Context, currentPassword, newPassword string) error {
	return c.doAuth(ctx, request{
		method: http.MethodPut,
		path:   "/profile/password",
		body: map[string]string{
			"current_password": currentPassword,
			"new_password":     newPassword,
		},
	}, nil)
}

// SetPassword sets an initial password for a social-only account. It returns a 409 API
// error when a password already exists.
func (c *Client) SetPassword(ctx context.Context, newPassword string) error {
	return c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/profile/set-password",
		body:   map[string]string{"new_password": newPassword},
	}, nil)
}

// DeleteAccount permanently deletes the authenticated account. Password is optional for
// social-only accounts; the API requires confirm_deletion=true. The caller is responsible
// for clearing any local token storage after a successful deletion.
func (c *Client) DeleteAccount(ctx context.Context, password string) error {
	err := c.doAuth(ctx, request{
		method: http.MethodDelete,
		path:   "/profile",
		body: map[string]any{
			"password":         password,
			"confirm_deletion": true,
		},
	}, nil)
	if err != nil {
		return err
	}
	c.store.Clear()
	return nil
}

// SocialAccounts lists the social accounts linked to the authenticated user.
func (c *Client) SocialAccounts(ctx context.Context) ([]SocialAccount, error) {
	var response struct {
		SocialAccounts []SocialAccount `json:"social_accounts"`
	}
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: "/profile/social-accounts", idempotent: true}, &response); err != nil {
		return nil, err
	}
	return response.SocialAccounts, nil
}

// UnlinkSocialAccount removes a linked social account by ID.
func (c *Client) UnlinkSocialAccount(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("authapi: social account ID is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodDelete,
		path:   "/profile/social-accounts/" + url.PathEscape(id),
	}, nil)
}
