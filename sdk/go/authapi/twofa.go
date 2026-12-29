package authapi

import (
	"context"
	"errors"
	"net/http"
)

// TOTPSetup is the enrolment payload: the shared secret and an otpauth:// URI to render
// as a QR code. Show it once; it is not readable later.
type TOTPSetup struct {
	Secret    string `json:"secret"`
	QRCodeURL string `json:"qr_code_url"`
}

// GenerateTOTP starts TOTP enrolment for the authenticated user.
func (c *Client) GenerateTOTP(ctx context.Context) (*TOTPSetup, error) {
	var setup TOTPSetup
	if err := c.doAuth(ctx, request{method: http.MethodPost, path: "/2fa/generate"}, &setup); err != nil {
		return nil, err
	}
	return &setup, nil
}

// VerifyTOTPSetup proves the authenticator works by submitting a code.
func (c *Client) VerifyTOTPSetup(ctx context.Context, code string) error {
	return c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/2fa/verify-setup",
		body:   map[string]string{"code": code},
	}, nil)
}

// Enable2FA turns TOTP on and returns the recovery codes. Show them once.
func (c *Client) Enable2FA(ctx context.Context) ([]string, error) {
	var response struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	if err := c.doAuth(ctx, request{method: http.MethodPost, path: "/2fa/enable"}, &response); err != nil {
		return nil, err
	}
	return response.RecoveryCodes, nil
}

// Disable2FA turns the second factor off for the authenticated user. The API requires a
// current verification code (TOTP or the active 2FA method's code); pass it explicitly.
// The variadic form keeps existing callers compiling while making the required argument
// visible to new code.
func (c *Client) Disable2FA(ctx context.Context, code ...string) error {
	verification := ""
	if len(code) > 0 {
		verification = code[0]
	}
	if verification == "" {
		return errors.New("authapi: current 2FA verification code is required")
	}
	return c.doAuth(ctx, request{
		method: http.MethodPost,
		path:   "/2fa/disable",
		body:   map[string]string{"code": verification},
	}, nil)
}

// Verify2FALogin completes a login challenge and stores the issued tokens.
func (c *Client) Verify2FALogin(ctx context.Context, tempToken, code string) (*Tokens, error) {
	var response tokenResponse
	_, err := c.send(ctx, request{
		method: http.MethodPost,
		path:   "/2fa/login-verify",
		body:   map[string]string{"temp_token": tempToken, "code": code},
	}, &response)
	if err != nil {
		return nil, err
	}

	tokens := response.tokens()
	if tokens.AccessToken == "" {
		return nil, errNoTokens
	}
	c.store.Save(tokens)
	return &tokens, nil
}
