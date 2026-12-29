package authapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// User is the profile shape returned by GET /profile.
type User struct {
	ID             string          `json:"id"`
	Email          string          `json:"email"`
	EmailVerified  bool            `json:"email_verified"`
	Name           string          `json:"name,omitempty"`
	FirstName      string          `json:"first_name,omitempty"`
	LastName       string          `json:"last_name,omitempty"`
	ProfilePicture string          `json:"profile_picture,omitempty"`
	Locale         string          `json:"locale,omitempty"`
	TwoFAEnabled   bool            `json:"two_fa_enabled"`
	TwoFAMethod    string          `json:"two_fa_method,omitempty"`
	HasPassword    bool            `json:"has_password"`
	Roles          []string        `json:"roles,omitempty"`
	CreatedAt      string          `json:"created_at,omitempty"`
	UpdatedAt      string          `json:"updated_at,omitempty"`
	SocialAccounts []SocialAccount `json:"social_accounts,omitempty"`
}

// TwoFAChallenge is returned by Login when the account has a second factor enabled.
type TwoFAChallenge struct {
	TempToken            string
	Method               string
	SMSRecoveryAvailable bool
}

// LoginResult carries either tokens (the account has no second factor) or a challenge.
// Exactly one field is set.
type LoginResult struct {
	Tokens    *Tokens
	Challenge *TwoFAChallenge
}

// Register creates a user. The account stays unverified until VerifyEmail is called with
// the token from the email.
func (c *Client) Register(ctx context.Context, email, password string) error {
	return c.doJSON(ctx, request{
		method: http.MethodPost,
		path:   "/register",
		body:   map[string]string{"email": email, "password": password},
	}, nil)
}

// VerifyEmail confirms the address with the token from the verification email.
func (c *Client) VerifyEmail(ctx context.Context, token string) error {
	return c.doJSON(ctx, request{
		method:     http.MethodGet,
		path:       "/verify-email?token=" + url.QueryEscape(token),
		idempotent: true,
	}, nil)
}

// ResendVerification asks for another verification email.
func (c *Client) ResendVerification(ctx context.Context, email string) error {
	return c.doJSON(ctx, request{
		method: http.MethodPost,
		path:   "/resend-verification",
		body:   map[string]string{"email": email},
	}, nil)
}

// ForgotPassword starts the password reset flow.
func (c *Client) ForgotPassword(ctx context.Context, email string) error {
	return c.doJSON(ctx, request{
		method: http.MethodPost,
		path:   "/forgot-password",
		body:   map[string]string{"email": email},
	}, nil)
}

// ResetPassword completes the reset flow with the token from the email.
func (c *Client) ResetPassword(ctx context.Context, token, newPassword string) error {
	return c.doJSON(ctx, request{
		method: http.MethodPost,
		path:   "/reset-password",
		body:   map[string]string{"token": token, "new_password": newPassword},
	}, nil)
}

// Login authenticates with a password. When the account has 2FA enabled the API answers
// 202 with a challenge instead of tokens; hand the temp token to Verify2FALogin.
func (c *Client) Login(ctx context.Context, email, password string) (*LoginResult, error) {
	var payload struct {
		tokenResponse
		RequiresTwoFA        bool   `json:"requires_2fa"`
		TempToken            string `json:"temp_token"`
		Method               string `json:"method"`
		SMSRecoveryAvailable bool   `json:"sms_recovery_available"`
	}

	status, err := c.send(ctx, request{
		method: http.MethodPost,
		path:   "/login",
		body:   map[string]string{"email": email, "password": password},
	}, &payload)
	if err != nil {
		return nil, err
	}

	if status == http.StatusAccepted || payload.RequiresTwoFA {
		return &LoginResult{Challenge: &TwoFAChallenge{
			TempToken:            payload.TempToken,
			Method:               payload.Method,
			SMSRecoveryAvailable: payload.SMSRecoveryAvailable,
		}}, nil
	}

	tokens := payload.tokens()
	if tokens.AccessToken == "" {
		return nil, errors.New("authapi: login response carried no access token")
	}
	c.store.Save(tokens)

	return &LoginResult{Tokens: &tokens}, nil
}

// Refresh rotates the token pair and stores the result.
func (c *Client) Refresh(ctx context.Context) (Tokens, error) {
	if err := c.refreshTokens(ctx); err != nil {
		return Tokens{}, err
	}
	tokens, _ := c.store.Load()
	return tokens, nil
}

// Logout blacklists the access token and revokes the refresh token, then clears the store.
func (c *Client) Logout(ctx context.Context) error {
	tokens, ok := c.store.Load()
	if !ok || tokens.AccessToken == "" {
		return errors.New("authapi: not logged in")
	}

	err := c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/logout",
		body: map[string]string{
			"access_token":  tokens.AccessToken,
			"refresh_token": tokens.RefreshToken,
		},
	}, nil)
	if err != nil {
		return err
	}

	c.store.Clear()
	return nil
}

// Profile returns the authenticated user.
func (c *Client) Profile(ctx context.Context) (*User, error) {
	var user User
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: "/profile", idempotent: true}, &user); err != nil {
		return nil, err
	}
	return &user, nil
}
