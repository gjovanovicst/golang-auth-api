package authapi

import (
	"context"
	"errors"
	"net/http"
	"net/url"
)

// BackupEmailStatus is the current backup-email state for 2FA recovery.
type BackupEmailStatus struct {
	BackupEmail  string `json:"backup_email,omitempty"`
	Verified     bool   `json:"verified"`
	PendingEmail string `json:"pending_email,omitempty"`
}

// PhoneStatus is the current phone-number state for SMS 2FA.
type PhoneStatus struct {
	PhoneNumber string `json:"phone_number,omitempty"`
	Verified    bool   `json:"verified"`
}

// TrustedDevice is a device remembered after a successful 2FA login.
type TrustedDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	UserAgent  string `json:"user_agent,omitempty"`
	IPAddress  string `json:"ip_address,omitempty"`
	LastUsedAt string `json:"last_used_at"`
	ExpiresAt  string `json:"expires_at"`
	CreatedAt  string `json:"created_at"`
}

// GenerateRecoveryCodes replaces the user's recovery codes after verifying a current 2FA
// code. Show the new codes once.
func (c *Client) GenerateRecoveryCodes(ctx context.Context, code string) ([]string, error) {
	if code == "" {
		return nil, errors.New("authapi: 2FA verification code is required")
	}
	var response struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/2fa/recovery-codes",
		body:   map[string]string{"code": code},
	}, &response); err != nil {
		return nil, err
	}
	return response.RecoveryCodes, nil
}

func (c *Client) enable2FAWithRecoveryCodes(ctx context.Context, path string) ([]string, error) {
	var response struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := c.doAuth(ctx, request{method: http.MethodPost, path: path}, &response); err != nil {
		return nil, err
	}
	return response.RecoveryCodes, nil
}

// EnableEmail2FA enables email-code 2FA and returns the recovery codes. Show them once.
func (c *Client) EnableEmail2FA(ctx context.Context) ([]string, error) {
	return c.enable2FAWithRecoveryCodes(ctx, "/2fa/email/enable")
}

// EnableSMS2FA enables SMS-code 2FA and returns the recovery codes. The phone number must
// already be verified.
func (c *Client) EnableSMS2FA(ctx context.Context) ([]string, error) {
	return c.enable2FAWithRecoveryCodes(ctx, "/2fa/sms/enable")
}

// EnableBackupEmail2FA enables backup-email 2FA and returns the recovery codes.
func (c *Client) EnableBackupEmail2FA(ctx context.Context) ([]string, error) {
	return c.enable2FAWithRecoveryCodes(ctx, "/2fa/backup-email/enable")
}

// DisableBackupEmail2FA disables backup-email 2FA when it is the current method.
func (c *Client) DisableBackupEmail2FA(ctx context.Context) error {
	return c.doAuth(ctx, request{method: http.MethodPost, path: "/2fa/backup-email/disable"}, nil)
}

// AddBackupEmail registers a backup address and sends a verification link.
func (c *Client) AddBackupEmail(ctx context.Context, email string) error {
	if email == "" {
		return errors.New("authapi: backup email is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/2fa/backup-email",
		body:   map[string]string{"backup_email": email},
	}, nil)
}

// VerifyBackupEmail confirms a backup address with the token from the verification email.
// The verification link endpoint is public and uses the app context, not a bearer token.
func (c *Client) VerifyBackupEmail(ctx context.Context, token string) error {
	if token == "" {
		return errors.New("authapi: backup email verification token is required")
	}
	return c.doJSON(ctx, request{
		method:     http.MethodGet,
		path:       "/2fa/backup-email/verify?token=" + url.QueryEscape(token),
		idempotent: true,
	}, nil)
}

// RemoveBackupEmail removes the configured backup address.
func (c *Client) RemoveBackupEmail(ctx context.Context) error {
	return c.doAuth(ctx, request{method: http.MethodDelete, path: "/2fa/backup-email"}, nil)
}

// BackupEmailStatus returns the backup address, its verification state and any pending
// verification address.
func (c *Client) BackupEmailStatus(ctx context.Context) (*BackupEmailStatus, error) {
	var status BackupEmailStatus
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: "/2fa/backup-email/status", idempotent: true}, &status); err != nil {
		return nil, err
	}
	return &status, nil
}

// AddPhone registers a phone number and sends an SMS verification code.
func (c *Client) AddPhone(ctx context.Context, phoneNumber string) error {
	if phoneNumber == "" {
		return errors.New("authapi: phone number is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/phone",
		body:   map[string]string{"phone_number": phoneNumber},
	}, nil)
}

// VerifyPhone confirms the phone number with the 6-digit SMS code.
func (c *Client) VerifyPhone(ctx context.Context, code string) error {
	if code == "" {
		return errors.New("authapi: phone verification code is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/phone/verify",
		body:   map[string]string{"code": code},
	}, nil)
}

// RemovePhone removes the configured phone number.
func (c *Client) RemovePhone(ctx context.Context) error {
	return c.doAuth(ctx, request{method: http.MethodDelete, path: "/phone"}, nil)
}

// PhoneStatus returns the current phone number and its verification state.
func (c *Client) PhoneStatus(ctx context.Context) (*PhoneStatus, error) {
	var status PhoneStatus
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: "/phone/status", idempotent: true}, &status); err != nil {
		return nil, err
	}
	return &status, nil
}

// TrustedDevices lists devices remembered for 2FA in this application.
func (c *Client) TrustedDevices(ctx context.Context) ([]TrustedDevice, error) {
	var response struct {
		Devices []TrustedDevice `json:"devices"`
	}
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: "/2fa/trusted-devices", idempotent: true}, &response); err != nil {
		return nil, err
	}
	return response.Devices, nil
}

// RevokeTrustedDevice removes one remembered device by ID.
func (c *Client) RevokeTrustedDevice(ctx context.Context, id string) error {
	if id == "" {
		return errors.New("authapi: trusted device ID is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodDelete,
		path:   "/2fa/trusted-devices/" + url.PathEscape(id),
	}, nil)
}

// RevokeAllTrustedDevices removes every remembered device for the current user and app.
func (c *Client) RevokeAllTrustedDevices(ctx context.Context) error {
	return c.doAuth(ctx, request{method: http.MethodDelete, path: "/2fa/trusted-devices"}, nil)
}
