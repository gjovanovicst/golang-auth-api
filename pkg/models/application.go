package models

import (
	"time"

	"github.com/google/uuid"
)

// Application represents a specific app belonging to a tenant
type Application struct {
	ID                        uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	TenantID                  uuid.UUID `gorm:"type:uuid;not null;index" json:"tenant_id"`
	Name                      string    `gorm:"not null" json:"name"`
	Description               string    `json:"description"`
	TwoFAIssuerName           string    `gorm:"default:''" json:"two_fa_issuer_name"`                   // Custom name shown in authenticator apps (overrides app name)
	TwoFAEnabled              bool      `gorm:"default:true" json:"two_fa_enabled"`                     // Master switch: allow 2FA for this application
	TwoFARequired             bool      `gorm:"default:false" json:"two_fa_required"`                   // Force all users to set up 2FA
	Email2FAEnabled           bool      `gorm:"default:false" json:"email_2fa_enabled"`                 // Allow email-based 2FA for this application
	Passkey2FAEnabled         bool      `gorm:"default:false" json:"passkey_2fa_enabled"`               // Allow passkey as a 2FA method
	PasskeyLoginEnabled       bool      `gorm:"default:false" json:"passkey_login_enabled"`             // Allow fully passwordless login via passkey
	MagicLinkEnabled          bool      `gorm:"default:false" json:"magic_link_enabled"`                // Allow passwordless login via email magic link
	TwoFAMethods              string    `gorm:"type:varchar(100);default:'totp'" json:"two_fa_methods"` // Comma-separated available methods: "totp", "email", "passkey", or combinations
	LoginNotificationsEnabled bool      `gorm:"default:false" json:"login_notifications_enabled"`       // Send email notifications on new device/location logins
	SuspiciousActivityAlerts  bool      `gorm:"default:false" json:"suspicious_activity_alerts"`        // Send email alerts for suspicious activity (brute force, etc.)
	// SMS-based recovery — allows users to register a phone number for SMS 2FA / recovery codes
	SMS2FAEnabled bool `gorm:"default:false" json:"sms_2fa_enabled"` // Allow SMS-based recovery codes for this application
	// Trusted device management — allows users to skip 2FA for a configurable number of days
	TrustedDeviceEnabled bool `gorm:"default:false" json:"trusted_device_enabled"` // Allow users to mark devices as trusted (skips 2FA)
	TrustedDeviceMaxDays int  `gorm:"default:30" json:"trusted_device_max_days"`   // How many days a device is trusted (default 30)

	// Brute-Force Protection — per-app overrides (NULL = use global default from .env)
	BfLockoutEnabled   *bool   `gorm:"default:null" json:"bf_lockout_enabled,omitempty"`                     // Override account lockout master switch
	BfLockoutThreshold *int    `gorm:"default:null" json:"bf_lockout_threshold,omitempty"`                   // Override failed attempts before lockout
	BfLockoutDurations *string `gorm:"type:varchar(255);default:null" json:"bf_lockout_durations,omitempty"` // Override escalating durations (comma-separated, e.g. "15m,30m,1h")
	BfLockoutWindow    *string `gorm:"type:varchar(50);default:null" json:"bf_lockout_window,omitempty"`     // Override sliding window for counting failures (e.g. "15m")
	BfLockoutTierTTL   *string `gorm:"type:varchar(50);default:null" json:"bf_lockout_tier_ttl,omitempty"`   // Override tier escalation persistence (e.g. "24h")
	BfDelayEnabled     *bool   `gorm:"default:null" json:"bf_delay_enabled,omitempty"`                       // Override progressive delay master switch
	BfDelayStartAfter  *int    `gorm:"default:null" json:"bf_delay_start_after,omitempty"`                   // Override failures before delays begin
	BfDelayMaxSeconds  *int    `gorm:"default:null" json:"bf_delay_max_seconds,omitempty"`                   // Override maximum delay cap
	BfDelayTierTTL     *string `gorm:"type:varchar(50);default:null" json:"bf_delay_tier_ttl,omitempty"`     // Override delay tier persistence (e.g. "30m")
	BfCaptchaEnabled   *bool   `gorm:"default:null" json:"bf_captcha_enabled,omitempty"`                     // Override CAPTCHA master switch
	BfCaptchaSiteKey   *string `gorm:"type:varchar(500);default:null" json:"bf_captcha_site_key,omitempty"`  // Override reCAPTCHA site key
	BfCaptchaSecretKey *string `gorm:"type:varchar(500);default:null" json:"-"`                              // Override reCAPTCHA secret key (hidden from API responses)
	BfCaptchaThreshold *int    `gorm:"default:null" json:"bf_captcha_threshold,omitempty"`                   // Override failures before CAPTCHA required

	// Rate limits — per-app overrides, requests per minute per client IP (NULL = compiled-in default)
	RLLoginPerMin    *int `gorm:"column:rl_login_per_min;default:null" json:"rl_login_per_min,omitempty"`       // Login limiter (api:login)
	RLRegisterPerMin *int `gorm:"column:rl_register_per_min;default:null" json:"rl_register_per_min,omitempty"` // Registration limiter (api:register)
	RL2FAPerMin      *int `gorm:"column:rl_2fa_per_min;default:null" json:"rl_2fa_per_min,omitempty"`           // 2FA verify/passkey limiters
	RLAPIPerMin      *int `gorm:"column:rl_api_per_min;default:null" json:"rl_api_per_min,omitempty"`           // Remaining api:* limiters

	// Audit log retention — per-app override in days (NULL = global preset / severity defaults)
	AuditRetentionDays *int `gorm:"column:audit_retention_days;default:null" json:"audit_retention_days,omitempty"` // Days activity logs of this app are kept

	// Email bounce/complaint ingestion — provider credentials and soft-bounce policy.
	// Secrets are never serialised: the Postmark token is stored only as a bcrypt hash.
	EmailIngestSESTopicARN       string `gorm:"column:email_ingest_ses_topic_arn;type:varchar(512);default:''" json:"-"`
	EmailIngestSendGridKey       string `gorm:"column:email_ingest_sendgrid_key;type:text;default:''" json:"-"`
	EmailIngestPostmarkTokenHash string `gorm:"column:email_ingest_postmark_token_hash;type:varchar(255);default:''" json:"-"`
	EmailSoftBounceThreshold     int    `gorm:"column:email_soft_bounce_threshold;default:3" json:"-"`
	EmailSoftBounceWindowHours   int    `gorm:"column:email_soft_bounce_window_hours;default:24" json:"-"`
	EmailSoftBounceExpiryDays    int    `gorm:"column:email_soft_bounce_expiry_days;default:30" json:"-"`

	// Self-hosted SMTP DSN/ARF mailbox reader (#72). The IMAP password is encrypted at
	// rest with the webhook encryption keyring; set maildir_path to read a local Maildir
	// instead of IMAP.
	EmailDSNEnabled        bool   `gorm:"column:email_dsn_enabled;default:false" json:"-"`
	EmailDSNHost           string `gorm:"column:email_dsn_host;type:varchar(255);default:''" json:"-"`
	EmailDSNPort           int    `gorm:"column:email_dsn_port;default:993" json:"-"`
	EmailDSNUsername       string `gorm:"column:email_dsn_username;type:varchar(255);default:''" json:"-"`
	EmailDSNPasswordEnc    []byte `gorm:"column:email_dsn_password_enc;type:bytea" json:"-"`
	EmailDSNPasswordKeyVer int16  `gorm:"column:email_dsn_password_key_version;default:0" json:"-"`
	EmailDSNMaildirPath    string `gorm:"column:email_dsn_maildir_path;type:varchar(500);default:''" json:"-"`

	// Frontend URL — per-app override for the frontend URL used in emails and WebAuthn origins.
	// Falls back to the FRONTEND_URL environment variable when empty.
	FrontendURL string `gorm:"type:varchar(500);default:''" json:"frontend_url"`

	// Email link paths — per-app path suffixes appended to FrontendURL when building
	// action links sent in transactional emails. Falls back to hardcoded defaults when empty.
	// Examples: "/auth/reset-password", "/account/verify", "/login/magic"
	ResetPasswordPath string `gorm:"type:varchar(500);default:''" json:"reset_password_path"` // Default: /reset-password
	MagicLinkPath     string `gorm:"type:varchar(500);default:''" json:"magic_link_path"`     // Default: /magic-link
	VerifyEmailPath   string `gorm:"type:varchar(500);default:''" json:"verify_email_path"`   // Default: /verify-email

	// OIDC Provider settings — allows this application to act as an OIDC issuer
	OIDCEnabled       bool   `gorm:"column:oidc_enabled;default:false" json:"oidc_enabled"`          // Master switch: expose OIDC endpoints for this app
	OIDCRSAPrivateKey string `gorm:"column:oidc_rsa_private_key;type:text;default:''" json:"-"`      // PEM-encoded RSA private key (generated on first use, never exposed)
	OIDCIDTokenTTL    int    `gorm:"column:oidc_id_token_ttl;default:3600" json:"oidc_id_token_ttl"` // ID token lifetime in seconds (default 1h)
	// Signing-key rotation state. Before the first rotation OIDCCurrentKeyID is empty and
	// the key id is the application UUID (legacy behaviour); after one it holds the
	// fingerprint of the current public key. The previous public key stays in the JWKS
	// until OIDCPreviousKeyRetireAt, which is at least one ID-token lifetime after rotation.
	OIDCCurrentKeyID        string     `gorm:"column:oidc_current_key_id;type:varchar(100);default:''" json:"-"`
	OIDCPreviousPublicKey   string     `gorm:"column:oidc_previous_public_key;type:text;default:''" json:"-"`
	OIDCPreviousKeyID       string     `gorm:"column:oidc_previous_key_id;type:varchar(100);default:''" json:"-"`
	OIDCPreviousKeyRetireAt *time.Time `gorm:"column:oidc_previous_key_retire_at" json:"-"`
	OIDCIssuerURL           string     `gorm:"column:oidc_issuer_url;type:varchar(500);default:''" json:"oidc_issuer_url"` // Optional custom issuer URL override (empty = auto-generated)

	// Login Page Branding — customize the look of login UIs for this application
	LoginLogoURL        string `gorm:"type:varchar(500);default:''" json:"login_logo_url"`       // URL to the app logo shown on login pages
	LoginTheme          string `gorm:"type:varchar(20);default:'auto'" json:"login_theme"`       // Color scheme for OIDC pages when no client theme is available: "auto", "light", "dark"
	LoginPrimaryColor   string `gorm:"type:varchar(20);default:''" json:"login_primary_color"`   // Primary brand color (e.g. "#4f46e5")
	LoginSecondaryColor string `gorm:"type:varchar(20);default:''" json:"login_secondary_color"` // Secondary brand color (e.g. "#7c3aed")
	LoginDisplayName    string `gorm:"type:varchar(200);default:''" json:"login_display_name"`   // Display name shown on login page (falls back to Name if empty)

	// Password Policy — per-app overrides for password strength and rotation requirements
	PwMinLength     int  `gorm:"default:8" json:"pw_min_length"`         // Minimum password length (default 8)
	PwMaxLength     int  `gorm:"default:128" json:"pw_max_length"`       // Maximum password length (default 128)
	PwRequireUpper  bool `gorm:"default:false" json:"pw_require_upper"`  // Require at least one uppercase letter
	PwRequireLower  bool `gorm:"default:false" json:"pw_require_lower"`  // Require at least one lowercase letter
	PwRequireDigit  bool `gorm:"default:false" json:"pw_require_digit"`  // Require at least one digit
	PwRequireSymbol bool `gorm:"default:false" json:"pw_require_symbol"` // Require at least one special character
	PwHistoryCount  int  `gorm:"default:0" json:"pw_history_count"`      // Number of previous passwords to remember (0 = disabled)
	PwMaxAgeDays    int  `gorm:"default:0" json:"pw_max_age_days"`       // Days before password expires (0 = never)
	// Breached-password screening: when enabled, registration and password changes are
	// checked against the Pwned Passwords range API (k-anonymity; only a 5-char SHA-1
	// prefix leaves the server). Off by default so existing applications are unchanged.
	PwBreachCheckEnabled bool `gorm:"column:pw_breach_check_enabled;default:false" json:"pw_breach_check_enabled"`
	PwBreachMinCount     int  `gorm:"column:pw_breach_min_count;default:1" json:"pw_breach_min_count"`

	// Token TTL overrides — per-app token lifetimes (0 = use global env var defaults)
	AccessTokenTTLMinutes int `gorm:"default:0" json:"access_token_ttl_minutes"` // Access token lifetime in minutes (0 = use ACCESS_TOKEN_EXPIRATION_MINUTES)
	RefreshTokenTTLHours  int `gorm:"default:0" json:"refresh_token_ttl_hours"`  // Refresh token lifetime in hours (0 = use REFRESH_TOKEN_EXPIRATION_HOURS)

	CreatedAt            time.Time             `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt            time.Time             `gorm:"autoUpdateTime" json:"updated_at"`
	OAuthProviderConfigs []OAuthProviderConfig `gorm:"foreignKey:AppID" json:"oauth_provider_configs"`
	EmailServerConfig    *EmailServerConfig    `gorm:"foreignKey:AppID" json:"email_server_config,omitempty"`
	OIDCClients          []OIDCClient          `gorm:"foreignKey:AppID" json:"oidc_clients,omitempty"`
}
