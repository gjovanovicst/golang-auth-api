package aitools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/admin"
	emailpkg "github.com/gjovanovicst/auth_api/internal/email"
	logsvc "github.com/gjovanovicst/auth_api/internal/log"
	"github.com/gjovanovicst/auth_api/internal/ratelimit"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// GormWriter executes the allowlisted AI write tools. Every method validates the target
// against the admin's active organisation (or super-admin role for global resources),
// performs one focused mutation and returns a short safe result. It never writes audit or
// logs; the confirmation service writes exactly one ADMIN_ACTION after success.
type GormWriter struct {
	DB       *gorm.DB
	Settings *admin.SettingsService
}

func NewGormWriter(db *gorm.DB, settings *admin.SettingsService) *GormWriter {
	return &GormWriter{DB: db, Settings: settings}
}

var aiWritableSettings = map[string]bool{
	"APP_NAME":                        true,
	"ACCESS_TOKEN_EXPIRATION_MINUTES": true,
	"REFRESH_TOKEN_EXPIRATION_HOURS":  true,
	"ALLOWED_REDIRECT_DOMAINS":        true,
	"DEFAULT_REDIRECT_URI":            true,
	"CORS_ALLOWED_ORIGINS":            true,
	"CORS_ALLOWED_METHODS":            true,
	"CORS_ALLOWED_HEADERS":            true,
	"CORS_EXPOSE_HEADERS":             true,
	"CORS_MAX_AGE_HOURS":              true,
	"CORS_ALLOW_CREDENTIALS":          true,
}

type updateApplicationArgs struct {
	AppID                     string  `json:"app_id"`
	Name                      *string `json:"name,omitempty"`
	Description               *string `json:"description,omitempty"`
	FrontendURL               *string `json:"frontend_url,omitempty"`
	TwoFAIssuerName           *string `json:"two_fa_issuer_name,omitempty"`
	TwoFAEnabled              *bool   `json:"two_fa_enabled,omitempty"`
	TwoFARequired             *bool   `json:"two_fa_required,omitempty"`
	Email2FAEnabled           *bool   `json:"email_2fa_enabled,omitempty"`
	Passkey2FAEnabled         *bool   `json:"passkey_2fa_enabled,omitempty"`
	PasskeyLoginEnabled       *bool   `json:"passkey_login_enabled,omitempty"`
	MagicLinkEnabled          *bool   `json:"magic_link_enabled,omitempty"`
	TwoFAMethods              *string `json:"two_fa_methods,omitempty"`
	LoginNotificationsEnabled *bool   `json:"login_notifications_enabled,omitempty"`
	SuspiciousActivityAlerts  *bool   `json:"suspicious_activity_alerts,omitempty"`
	SMS2FAEnabled             *bool   `json:"sms_2fa_enabled,omitempty"`
	TrustedDeviceEnabled      *bool   `json:"trusted_device_enabled,omitempty"`
	TrustedDeviceMaxDays      *int    `json:"trusted_device_max_days,omitempty"`
	BfLockoutEnabled          *bool   `json:"bf_lockout_enabled,omitempty"`
	BfLockoutThreshold        *int    `json:"bf_lockout_threshold,omitempty"`
	BfLockoutDurations        *string `json:"bf_lockout_durations,omitempty"`
	BfLockoutWindow           *string `json:"bf_lockout_window,omitempty"`
	BfLockoutTierTTL          *string `json:"bf_lockout_tier_ttl,omitempty"`
	BfDelayEnabled            *bool   `json:"bf_delay_enabled,omitempty"`
	BfDelayStartAfter         *int    `json:"bf_delay_start_after,omitempty"`
	BfDelayMaxSeconds         *int    `json:"bf_delay_max_seconds,omitempty"`
	BfDelayTierTTL            *string `json:"bf_delay_tier_ttl,omitempty"`
	BfCaptchaEnabled          *bool   `json:"bf_captcha_enabled,omitempty"`
	BfCaptchaSiteKey          *string `json:"bf_captcha_site_key,omitempty"`
	BfCaptchaThreshold        *int    `json:"bf_captcha_threshold,omitempty"`
	RLLoginPerMin             *int    `json:"rl_login_per_min,omitempty"`
	RLRegisterPerMin          *int    `json:"rl_register_per_min,omitempty"`
	RL2FAPerMin               *int    `json:"rl_2fa_per_min,omitempty"`
	RLAPIPerMin               *int    `json:"rl_api_per_min,omitempty"`
	AuditRetentionDays        *int    `json:"audit_retention_days,omitempty"`
	ResetPasswordPath         *string `json:"reset_password_path,omitempty"`
	MagicLinkPath             *string `json:"magic_link_path,omitempty"`
	VerifyEmailPath           *string `json:"verify_email_path,omitempty"`
	OIDCEnabled               *bool   `json:"oidc_enabled,omitempty"`
	OIDCIDTokenTTL            *int    `json:"oidc_id_token_ttl,omitempty"`
	OIDCIssuerURL             *string `json:"oidc_issuer_url,omitempty"`
	LoginLogoURL              *string `json:"login_logo_url,omitempty"`
	LoginTheme                *string `json:"login_theme,omitempty"`
	LoginPrimaryColor         *string `json:"login_primary_color,omitempty"`
	LoginSecondaryColor       *string `json:"login_secondary_color,omitempty"`
	LoginDisplayName          *string `json:"login_display_name,omitempty"`
	PwMinLength               *int    `json:"pw_min_length,omitempty"`
	PwMaxLength               *int    `json:"pw_max_length,omitempty"`
	PwRequireUpper            *bool   `json:"pw_require_upper,omitempty"`
	PwRequireLower            *bool   `json:"pw_require_lower,omitempty"`
	PwRequireDigit            *bool   `json:"pw_require_digit,omitempty"`
	PwRequireSymbol           *bool   `json:"pw_require_symbol,omitempty"`
	PwHistoryCount            *int    `json:"pw_history_count,omitempty"`
	PwMaxAgeDays              *int    `json:"pw_max_age_days,omitempty"`
	PwBreachCheckEnabled      *bool   `json:"pw_breach_check_enabled,omitempty"`
	PwBreachMinCount          *int    `json:"pw_breach_min_count,omitempty"`
	AccessTokenTTLMinutes     *int    `json:"access_token_ttl_minutes,omitempty"`
	RefreshTokenTTLHours      *int    `json:"refresh_token_ttl_hours,omitempty"`
}

func (a updateApplicationArgs) validate() error {
	if _, err := uuid.Parse(a.AppID); err != nil {
		return errors.New("app_id must be a UUID")
	}
	if a.Name != nil {
		if name := strings.TrimSpace(*a.Name); name == "" || len([]rune(name)) > 200 {
			return errors.New("name must be 1-200 characters")
		}
	}
	if a.Description != nil && len([]rune(*a.Description)) > 2000 {
		return errors.New("description must be at most 2000 characters")
	}
	for name, value := range map[string]*string{
		"frontend_url": a.FrontendURL, "two_fa_issuer_name": a.TwoFAIssuerName,
		"oidc_issuer_url": a.OIDCIssuerURL, "login_logo_url": a.LoginLogoURL,
		"reset_password_path": a.ResetPasswordPath, "magic_link_path": a.MagicLinkPath,
		"verify_email_path": a.VerifyEmailPath,
	} {
		if value != nil && len([]rune(*value)) > 500 {
			return fmt.Errorf("%s must be at most 500 characters", name)
		}
	}
	for name, value := range map[string]*int{
		"trusted_device_max_days": a.TrustedDeviceMaxDays, "pw_min_length": a.PwMinLength,
		"pw_max_length": a.PwMaxLength, "pw_history_count": a.PwHistoryCount,
		"pw_max_age_days": a.PwMaxAgeDays, "pw_breach_min_count": a.PwBreachMinCount,
		"oidc_id_token_ttl": a.OIDCIDTokenTTL, "access_token_ttl_minutes": a.AccessTokenTTLMinutes,
		"refresh_token_ttl_hours": a.RefreshTokenTTLHours, "audit_retention_days": a.AuditRetentionDays,
	} {
		if value != nil && *value < 0 {
			return fmt.Errorf("%s must not be negative", name)
		}
	}
	if a.TrustedDeviceMaxDays != nil && (*a.TrustedDeviceMaxDays < 1 || *a.TrustedDeviceMaxDays > 3650) {
		return errors.New("trusted_device_max_days must be 1-3650")
	}
	if a.AuditRetentionDays != nil && (*a.AuditRetentionDays < 1 || *a.AuditRetentionDays > logsvc.MaxAuditRetentionDays) {
		return fmt.Errorf("audit_retention_days must be 1-%d", logsvc.MaxAuditRetentionDays)
	}
	if a.LoginTheme != nil {
		switch *a.LoginTheme {
		case "auto", "light", "dark":
		default:
			return errors.New("login_theme must be auto, light or dark")
		}
	}
	return nil
}

type createApplicationArgs struct {
	TenantID             string `json:"tenant_id"`
	Name                 string `json:"name"`
	Description          string `json:"description,omitempty"`
	FrontendURL          string `json:"frontend_url,omitempty"`
	TwoFAIssuerName      string `json:"two_fa_issuer_name,omitempty"`
	TwoFAEnabled         *bool  `json:"two_fa_enabled,omitempty"`
	TwoFARequired        *bool  `json:"two_fa_required,omitempty"`
	Email2FAEnabled      *bool  `json:"email_2fa_enabled,omitempty"`
	Passkey2FAEnabled    *bool  `json:"passkey_2fa_enabled,omitempty"`
	PasskeyLoginEnabled  *bool  `json:"passkey_login_enabled,omitempty"`
	MagicLinkEnabled     *bool  `json:"magic_link_enabled,omitempty"`
	SMS2FAEnabled        *bool  `json:"sms_2fa_enabled,omitempty"`
	TrustedDeviceEnabled *bool  `json:"trusted_device_enabled,omitempty"`
	TrustedDeviceMaxDays *int   `json:"trusted_device_max_days,omitempty"`
	OIDCEnabled          *bool  `json:"oidc_enabled,omitempty"`
}

func (a createApplicationArgs) validate() error {
	if _, err := uuid.Parse(a.TenantID); err != nil {
		return errors.New("tenant_id must be a UUID")
	}
	if name := strings.TrimSpace(a.Name); name == "" || len([]rune(name)) > 200 {
		return errors.New("name must be 1-200 characters")
	}
	if len([]rune(a.Description)) > 2000 {
		return errors.New("description must be at most 2000 characters")
	}
	if len([]rune(a.FrontendURL)) > 500 || len([]rune(a.TwoFAIssuerName)) > 200 {
		return errors.New("frontend_url or two_fa_issuer_name is too long")
	}
	if a.TrustedDeviceMaxDays != nil && (*a.TrustedDeviceMaxDays < 1 || *a.TrustedDeviceMaxDays > 3650) {
		return errors.New("trusted_device_max_days must be 1-3650")
	}
	return nil
}

type createOIDCClientArgs struct {
	AppID          string `json:"app_id"`
	Name           string `json:"name"`
	Description    string `json:"description,omitempty"`
	RedirectURIs   string `json:"redirect_uris"`
	GrantTypes     string `json:"allowed_grant_types,omitempty"`
	Scopes         string `json:"allowed_scopes,omitempty"`
	RequireConsent *bool  `json:"require_consent,omitempty"`
	LogoURL        string `json:"logo_url,omitempty"`
	LoginTheme     string `json:"login_theme,omitempty"`
	LoginPrimary   string `json:"login_primary_color,omitempty"`
}

func (a createOIDCClientArgs) validate() error {
	if _, err := uuid.Parse(a.AppID); err != nil {
		return errors.New("app_id must be a UUID")
	}
	if name := strings.TrimSpace(a.Name); name == "" || len([]rune(name)) > 200 {
		return errors.New("name must be 1-200 characters")
	}
	var uris []string
	if err := json.Unmarshal([]byte(a.RedirectURIs), &uris); err != nil || len(uris) == 0 {
		return errors.New("redirect_uris must be a non-empty JSON array of URLs")
	}
	for _, uri := range uris {
		if !strings.HasPrefix(uri, "https://") && !strings.HasPrefix(uri, "http://") {
			return errors.New("redirect_uris must be absolute http(s) URLs")
		}
	}
	if a.LoginTheme != "" {
		switch a.LoginTheme {
		case "auto", "light", "dark":
		default:
			return errors.New("login_theme must be auto, light or dark")
		}
	}
	return nil
}

type createIPRuleArgs struct {
	AppID       string `json:"app_id"`
	RuleType    string `json:"rule_type"`
	MatchType   string `json:"match_type"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
	IsActive    *bool  `json:"is_active,omitempty"`
}

func (a createIPRuleArgs) validate() error {
	if _, err := uuid.Parse(a.AppID); err != nil {
		return errors.New("app_id must be a UUID")
	}
	if a.RuleType != "allow" && a.RuleType != "block" {
		return errors.New("rule_type must be allow or block")
	}
	if a.MatchType != "ip" && a.MatchType != "cidr" && a.MatchType != "country" {
		return errors.New("match_type must be ip, cidr or country")
	}
	if v := strings.TrimSpace(a.Value); v == "" || len([]rune(v)) > 100 {
		return errors.New("value must be 1-100 characters")
	}
	if len([]rune(a.Description)) > 500 {
		return errors.New("description must be at most 500 characters")
	}
	return nil
}

type deleteIPRuleArgs struct {
	RuleID string `json:"rule_id"`
}

func (a deleteIPRuleArgs) validate() error {
	_, err := uuid.Parse(a.RuleID)
	if err != nil {
		return errors.New("rule_id must be a UUID")
	}
	return nil
}

type unlockUserArgs struct {
	UserID string `json:"user_id"`
}

func (a unlockUserArgs) validate() error {
	_, err := uuid.Parse(a.UserID)
	if err != nil {
		return errors.New("user_id must be a UUID")
	}
	return nil
}

type createRoleArgs struct {
	AppID       string `json:"app_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (a createRoleArgs) validate() error {
	if _, err := uuid.Parse(a.AppID); err != nil {
		return errors.New("app_id must be a UUID")
	}
	if name := strings.TrimSpace(a.Name); name == "" || len([]rune(name)) > 100 {
		return errors.New("name must be 1-100 characters")
	}
	if len([]rune(a.Description)) > 500 {
		return errors.New("description must be at most 500 characters")
	}
	return nil
}

type createTenantArgs struct {
	Name string `json:"name"`
}

func (a createTenantArgs) validate() error {
	if name := strings.TrimSpace(a.Name); name == "" || len([]rune(name)) > 150 {
		return errors.New("name must be 1-150 characters")
	}
	return nil
}

type updateEmailTypeArgs struct {
	EmailTypeID string  `json:"email_type_id"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	IsActive    *bool   `json:"is_active,omitempty"`
}

func (a updateEmailTypeArgs) validate() error {
	if _, err := uuid.Parse(a.EmailTypeID); err != nil {
		return errors.New("email_type_id must be a UUID")
	}
	if a.Name == nil && a.Description == nil && a.IsActive == nil {
		return errors.New("at least one field is required")
	}
	if a.Name != nil {
		if name := strings.TrimSpace(*a.Name); name == "" || len([]rune(name)) > 100 {
			return errors.New("name must be 1-100 characters")
		}
	}
	if a.Description != nil && len([]rune(*a.Description)) > 2000 {
		return errors.New("description must be at most 2000 characters")
	}
	return nil
}

type addEmailSuppressionArgs struct {
	AppID     string     `json:"app_id"`
	Email     string     `json:"email"`
	Reason    string     `json:"reason"`
	Note      string     `json:"note,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (a addEmailSuppressionArgs) validate() error {
	if _, err := uuid.Parse(a.AppID); err != nil {
		return errors.New("app_id must be a UUID")
	}
	if _, err := emailpkg.NormalizeSuppressionEmail(a.Email); err != nil {
		return errors.New("email must be a valid address")
	}
	if err := emailpkg.ValidateSuppressionReason(a.Reason); err != nil {
		return errors.New("reason must be hard_bounce, soft_bounce, complaint or manual")
	}
	if len([]rune(a.Note)) > 1000 {
		return errors.New("note must be at most 1000 characters")
	}
	if a.ExpiresAt != nil && !a.ExpiresAt.IsZero() && a.ExpiresAt.Before(time.Now()) {
		return errors.New("expires_at must be in the future")
	}
	return nil
}

type deleteEmailSuppressionArgs struct {
	SuppressionID string `json:"suppression_id"`
}

func (a deleteEmailSuppressionArgs) validate() error {
	if _, err := uuid.Parse(a.SuppressionID); err != nil {
		return errors.New("suppression_id must be a UUID")
	}
	return nil
}

type updateSettingArgs struct {
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
	Reset bool   `json:"reset,omitempty"`
}

func (a updateSettingArgs) validate() error {
	if strings.TrimSpace(a.Key) == "" {
		return errors.New("key is required")
	}
	if a.Reset && a.Value != "" {
		return errors.New("value must be empty when reset is true")
	}
	if !aiWritableSettings[a.Key] {
		return errors.New("setting is not in the AI write allowlist")
	}
	if def := admin.GetSettingDefinition(a.Key); def == nil || def.Sensitive {
		return errors.New("setting is unknown or sensitive")
	}
	return nil
}

type updateOIDCClientArgs struct {
	ClientID          string  `json:"client_id"`
	Name              *string `json:"name,omitempty"`
	Description       *string `json:"description,omitempty"`
	RedirectURIs      *string `json:"redirect_uris,omitempty"`
	AllowedGrantTypes *string `json:"allowed_grant_types,omitempty"`
	AllowedScopes     *string `json:"allowed_scopes,omitempty"`
	RequireConsent    *bool   `json:"require_consent,omitempty"`
	IsConfidential    *bool   `json:"is_confidential,omitempty"`
	PKCERequired      *bool   `json:"pkce_required,omitempty"`
	IsActive          *bool   `json:"is_active,omitempty"`
}

func (a updateOIDCClientArgs) validate() error {
	if strings.TrimSpace(a.ClientID) == "" {
		return errors.New("client_id is required")
	}
	if a.Name == nil && a.Description == nil && a.RedirectURIs == nil && a.AllowedGrantTypes == nil &&
		a.AllowedScopes == nil && a.RequireConsent == nil && a.IsConfidential == nil && a.PKCERequired == nil && a.IsActive == nil {
		return errors.New("at least one metadata field is required")
	}
	if a.Name != nil {
		if name := strings.TrimSpace(*a.Name); name == "" || len([]rune(name)) > 200 {
			return errors.New("name must be 1-200 characters")
		}
	}
	if a.Description != nil && len([]rune(*a.Description)) > 2000 {
		return errors.New("description must be at most 2000 characters")
	}
	if a.RedirectURIs != nil && len([]rune(*a.RedirectURIs)) > 4000 {
		return errors.New("redirect_uris must be at most 4000 characters")
	}
	return nil
}

type toggleWebhookEndpointArgs struct {
	EndpointID string `json:"endpoint_id"`
	IsActive   *bool  `json:"is_active"`
}

func (a toggleWebhookEndpointArgs) validate() error {
	if _, err := uuid.Parse(a.EndpointID); err != nil {
		return errors.New("endpoint_id must be a UUID")
	}
	if a.IsActive == nil {
		return errors.New("is_active is required")
	}
	return nil
}

type setAuditRetentionArgs struct {
	Days int `json:"days"`
}

func (a setAuditRetentionArgs) validate() error {
	if a.Days < 1 || a.Days > logsvc.MaxAuditRetentionDays {
		return fmt.Errorf("days must be between 1 and %d", logsvc.MaxAuditRetentionDays)
	}
	return nil
}

func (w *GormWriter) appInOrg(ctx context.Context, organizationID, appID uuid.UUID) (bool, error) {
	var count int64
	err := w.DB.WithContext(ctx).Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", appID, organizationID).Count(&count).Error
	return count > 0, err
}

func (w *GormWriter) requireApp(ctx context.Context, organizationID uuid.UUID, raw string) (uuid.UUID, error) {
	appID, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.New("invalid application id")
	}
	ok, err := w.appInOrg(ctx, organizationID, appID)
	if err != nil {
		return uuid.Nil, errors.New("could not verify the application")
	}
	if !ok {
		return uuid.Nil, errors.New("application not found in the active organisation")
	}
	return appID, nil
}

func (w *GormWriter) isSuperAdmin(ctx context.Context, adminID uuid.UUID) (bool, error) {
	var count int64
	err := w.DB.WithContext(ctx).Model(&models.AdminAccount{}).
		Where("id = ? AND is_super_admin = ?", adminID, true).Count(&count).Error
	return count > 0, err
}

func (w *GormWriter) requireSuperAdmin(ctx context.Context, adminID uuid.UUID) error {
	ok, err := w.isSuperAdmin(ctx, adminID)
	if err != nil {
		return errors.New("could not verify the administrator")
	}
	if !ok {
		return errors.New("this action requires a super-admin")
	}
	return nil
}

func (w *GormWriter) UpdateApplication(ctx context.Context, organizationID, adminID uuid.UUID, args updateApplicationArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	appID, err := w.requireApp(ctx, organizationID, args.AppID)
	if err != nil {
		return "", err
	}
	updates := map[string]any{}
	setString := func(key string, value *string) {
		if value != nil {
			updates[key] = strings.TrimSpace(*value)
		}
	}
	setBool := func(key string, value *bool) {
		if value != nil {
			updates[key] = *value
		}
	}
	setInt := func(key string, value *int) {
		if value != nil {
			updates[key] = *value
		}
	}
	setString("name", args.Name)
	setString("description", args.Description)
	setString("frontend_url", args.FrontendURL)
	setString("two_fa_issuer_name", args.TwoFAIssuerName)
	setBool("two_fa_enabled", args.TwoFAEnabled)
	setBool("two_fa_required", args.TwoFARequired)
	setBool("email_2fa_enabled", args.Email2FAEnabled)
	setBool("passkey_2fa_enabled", args.Passkey2FAEnabled)
	setBool("passkey_login_enabled", args.PasskeyLoginEnabled)
	setBool("magic_link_enabled", args.MagicLinkEnabled)
	setString("two_fa_methods", args.TwoFAMethods)
	setBool("login_notifications_enabled", args.LoginNotificationsEnabled)
	setBool("suspicious_activity_alerts", args.SuspiciousActivityAlerts)
	setBool("sms_2fa_enabled", args.SMS2FAEnabled)
	setBool("trusted_device_enabled", args.TrustedDeviceEnabled)
	setInt("trusted_device_max_days", args.TrustedDeviceMaxDays)
	setBool("bf_lockout_enabled", args.BfLockoutEnabled)
	setInt("bf_lockout_threshold", args.BfLockoutThreshold)
	setString("bf_lockout_durations", args.BfLockoutDurations)
	setString("bf_lockout_window", args.BfLockoutWindow)
	setString("bf_lockout_tier_ttl", args.BfLockoutTierTTL)
	setBool("bf_delay_enabled", args.BfDelayEnabled)
	setInt("bf_delay_start_after", args.BfDelayStartAfter)
	setInt("bf_delay_max_seconds", args.BfDelayMaxSeconds)
	setString("bf_delay_tier_ttl", args.BfDelayTierTTL)
	setBool("bf_captcha_enabled", args.BfCaptchaEnabled)
	setString("bf_captcha_site_key", args.BfCaptchaSiteKey)
	setInt("bf_captcha_threshold", args.BfCaptchaThreshold)
	setInt("rl_login_per_min", args.RLLoginPerMin)
	setInt("rl_register_per_min", args.RLRegisterPerMin)
	setInt("rl_2fa_per_min", args.RL2FAPerMin)
	setInt("rl_api_per_min", args.RLAPIPerMin)
	setString("reset_password_path", args.ResetPasswordPath)
	setString("magic_link_path", args.MagicLinkPath)
	setString("verify_email_path", args.VerifyEmailPath)
	setBool("oidc_enabled", args.OIDCEnabled)
	setInt("oidc_id_token_ttl", args.OIDCIDTokenTTL)
	setString("oidc_issuer_url", args.OIDCIssuerURL)
	setString("login_logo_url", args.LoginLogoURL)
	setString("login_theme", args.LoginTheme)
	setString("login_primary_color", args.LoginPrimaryColor)
	setString("login_secondary_color", args.LoginSecondaryColor)
	setString("login_display_name", args.LoginDisplayName)
	setInt("pw_min_length", args.PwMinLength)
	setInt("pw_max_length", args.PwMaxLength)
	setBool("pw_require_upper", args.PwRequireUpper)
	setBool("pw_require_lower", args.PwRequireLower)
	setBool("pw_require_digit", args.PwRequireDigit)
	setBool("pw_require_symbol", args.PwRequireSymbol)
	setInt("pw_history_count", args.PwHistoryCount)
	setInt("pw_max_age_days", args.PwMaxAgeDays)
	setBool("pw_breach_check_enabled", args.PwBreachCheckEnabled)
	setInt("pw_breach_min_count", args.PwBreachMinCount)
	setInt("access_token_ttl_minutes", args.AccessTokenTTLMinutes)
	setInt("refresh_token_ttl_hours", args.RefreshTokenTTLHours)
	if len(updates) == 0 && args.AuditRetentionDays == nil {
		return "", errors.New("at least one application field is required")
	}
	if len(updates) > 0 {
		if err := w.DB.WithContext(ctx).Model(&models.Application{}).Where("id = ?", appID).Updates(updates).Error; err != nil {
			return "", errors.New("application could not be updated")
		}
	}
	if args.AuditRetentionDays != nil {
		if _, _, err := logsvc.SaveAppAuditRetention(w.DB, appID, args.AuditRetentionDays); err != nil {
			return "", errors.New("application audit retention could not be updated")
		}
	}
	if args.RLLoginPerMin != nil || args.RLRegisterPerMin != nil || args.RL2FAPerMin != nil || args.RLAPIPerMin != nil {
		ratelimit.Invalidate(appID)
	}
	return fmt.Sprintf("Application %s updated.", appID), nil
}

func (w *GormWriter) CreateApplication(ctx context.Context, organizationID, adminID uuid.UUID, args createApplicationArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	tenantID, _ := uuid.Parse(args.TenantID)
	var tenant models.Tenant
	if err := w.DB.WithContext(ctx).Where("id = ? AND organization_id = ?", tenantID, organizationID).First(&tenant).Error; err != nil {
		return "", errors.New("tenant not found in the active organisation")
	}
	app := models.Application{
		TenantID: tenantID, Name: strings.TrimSpace(args.Name), Description: strings.TrimSpace(args.Description),
		FrontendURL: strings.TrimSpace(args.FrontendURL), TwoFAIssuerName: strings.TrimSpace(args.TwoFAIssuerName),
		TwoFAEnabled: true, PwMinLength: 8, PwMaxLength: 128, TrustedDeviceMaxDays: 30,
	}
	if args.TwoFAEnabled != nil {
		app.TwoFAEnabled = *args.TwoFAEnabled
	}
	if args.TwoFARequired != nil {
		app.TwoFARequired = *args.TwoFARequired
	}
	if args.Email2FAEnabled != nil {
		app.Email2FAEnabled = *args.Email2FAEnabled
	}
	if args.Passkey2FAEnabled != nil {
		app.Passkey2FAEnabled = *args.Passkey2FAEnabled
	}
	if args.PasskeyLoginEnabled != nil {
		app.PasskeyLoginEnabled = *args.PasskeyLoginEnabled
	}
	if args.MagicLinkEnabled != nil {
		app.MagicLinkEnabled = *args.MagicLinkEnabled
	}
	if args.SMS2FAEnabled != nil {
		app.SMS2FAEnabled = *args.SMS2FAEnabled
	}
	if args.TrustedDeviceEnabled != nil {
		app.TrustedDeviceEnabled = *args.TrustedDeviceEnabled
	}
	if args.TrustedDeviceMaxDays != nil {
		app.TrustedDeviceMaxDays = *args.TrustedDeviceMaxDays
	}
	if args.OIDCEnabled != nil {
		app.OIDCEnabled = *args.OIDCEnabled
	}
	if err := w.DB.WithContext(ctx).Create(&app).Error; err != nil {
		return "", errors.New("application could not be created")
	}
	// GORM's default tag for two_fa_enabled is true; make an explicit false stick.
	if args.TwoFAEnabled != nil && !*args.TwoFAEnabled {
		if err := w.DB.WithContext(ctx).Model(&app).Update("two_fa_enabled", false).Error; err != nil {
			return "", errors.New("application was created but two_fa_enabled could not be saved")
		}
	}
	_ = admin.NewRepository(w.DB).SeedDefaultRolesForApp(app.ID)
	return fmt.Sprintf("Application %s created (id %s, tenant %s).", app.Name, app.ID, tenant.ID), nil
}

func (w *GormWriter) CreateOIDCClient(ctx context.Context, organizationID, adminID uuid.UUID, args createOIDCClientArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	appID, err := w.requireApp(ctx, organizationID, args.AppID)
	if err != nil {
		return "", err
	}
	var count int64
	if err := w.DB.WithContext(ctx).Model(&models.OIDCClient{}).Where("app_id = ?", appID).Count(&count).Error; err != nil {
		return "", errors.New("could not check existing OIDC clients")
	}
	if count > 0 {
		return "", errors.New("application already has an OIDC client; use update_oidc_client for metadata")
	}
	clientIDBytes := make([]byte, 16)
	secretBytes := make([]byte, 32)
	if _, err := rand.Read(clientIDBytes); err != nil {
		return "", errors.New("could not generate an OIDC client id")
	}
	if _, err := rand.Read(secretBytes); err != nil {
		return "", errors.New("could not generate an OIDC client secret")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(hex.EncodeToString(secretBytes)), 12)
	if err != nil {
		return "", errors.New("could not generate an OIDC client secret")
	}
	grants := strings.TrimSpace(args.GrantTypes)
	if grants == "" {
		grants = "authorization_code,refresh_token"
	}
	scopes := strings.TrimSpace(args.Scopes)
	if scopes == "" {
		scopes = "openid profile email"
	}
	theme := args.LoginTheme
	if theme == "" {
		theme = "auto"
	}
	requireConsent := true
	if args.RequireConsent != nil {
		requireConsent = *args.RequireConsent
	}
	client := models.OIDCClient{
		AppID: appID, Name: strings.TrimSpace(args.Name), Description: strings.TrimSpace(args.Description),
		ClientID: "ai-" + hex.EncodeToString(clientIDBytes), ClientSecretHash: string(hash),
		RedirectURIs: strings.TrimSpace(args.RedirectURIs), AllowedGrantTypes: grants, AllowedScopes: scopes,
		RequireConsent: requireConsent, IsConfidential: false, PKCERequired: true,
		LogoURL: strings.TrimSpace(args.LogoURL), LoginTheme: theme, LoginPrimaryColor: strings.TrimSpace(args.LoginPrimary),
		IsActive: true,
	}
	if err := w.DB.WithContext(ctx).Create(&client).Error; err != nil {
		return "", errors.New("OIDC public client could not be created")
	}
	// GORM's model defaults would insert is_confidential=true and require_consent=true for
	// zero-valued bool fields. Force the public-client flags explicitly so a public PKCE
	// client is never stored as confidential/always-consenting.
	if err := w.DB.WithContext(ctx).Model(&client).Updates(map[string]any{
		"is_confidential": false, "pkce_required": true, "require_consent": requireConsent,
	}).Error; err != nil {
		return "", errors.New("OIDC public client was created but its flags could not be saved")
	}
	return fmt.Sprintf("Public PKCE OIDC client %s created for app %s (no secret returned; use authorization_code + PKCE).", client.ClientID, appID), nil
}

func (w *GormWriter) CreateIPRule(ctx context.Context, organizationID, adminID uuid.UUID, args createIPRuleArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	appID, err := w.requireApp(ctx, organizationID, args.AppID)
	if err != nil {
		return "", err
	}
	active := true
	if args.IsActive != nil {
		active = *args.IsActive
	}
	rule := models.IPRule{AppID: appID, RuleType: args.RuleType, MatchType: args.MatchType,
		Value: strings.TrimSpace(args.Value), Description: strings.TrimSpace(args.Description), IsActive: active}
	if err := w.DB.WithContext(ctx).Create(&rule).Error; err != nil {
		return "", errors.New("IP rule could not be created")
	}
	return fmt.Sprintf("IP rule %s created.", rule.ID), nil
}

func (w *GormWriter) DeleteIPRule(ctx context.Context, organizationID, adminID uuid.UUID, args deleteIPRuleArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	ruleID, _ := uuid.Parse(args.RuleID)
	var rule models.IPRule
	if err := w.DB.WithContext(ctx).Where("id = ?", ruleID).First(&rule).Error; err != nil {
		return "", errors.New("IP rule not found in the active organisation")
	}
	ok, err := w.appInOrg(ctx, organizationID, rule.AppID)
	if err != nil || !ok {
		return "", errors.New("IP rule not found in the active organisation")
	}
	if err := w.DB.WithContext(ctx).Delete(&models.IPRule{}, "id = ?", ruleID).Error; err != nil {
		return "", errors.New("IP rule could not be deleted")
	}
	return fmt.Sprintf("IP rule %s deleted.", rule.ID), nil
}

func (w *GormWriter) UnlockUser(ctx context.Context, organizationID, adminID uuid.UUID, args unlockUserArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	userID, _ := uuid.Parse(args.UserID)
	var user models.User
	if err := w.DB.WithContext(ctx).Where("id = ? AND organization_id = ?", userID, organizationID).First(&user).Error; err != nil {
		return "", errors.New("user not found in the active organisation")
	}
	if err := w.DB.WithContext(ctx).Model(&user).Updates(map[string]any{
		"locked_at": nil, "lock_reason": "", "lock_expires_at": nil,
	}).Error; err != nil {
		return "", errors.New("user could not be unlocked")
	}
	return fmt.Sprintf("User %s unlocked.", user.ID), nil
}

func (w *GormWriter) CreateRole(ctx context.Context, organizationID, adminID uuid.UUID, args createRoleArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	appID, err := w.requireApp(ctx, organizationID, args.AppID)
	if err != nil {
		return "", err
	}
	role := models.Role{AppID: appID, Name: strings.TrimSpace(args.Name), Description: strings.TrimSpace(args.Description)}
	if err := w.DB.WithContext(ctx).Create(&role).Error; err != nil {
		return "", errors.New("role could not be created")
	}
	return fmt.Sprintf("Role %s created.", role.ID), nil
}

func (w *GormWriter) CreateTenant(ctx context.Context, organizationID, adminID uuid.UUID, args createTenantArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	tenant := models.Tenant{OrganizationID: organizationID, Name: strings.TrimSpace(args.Name)}
	if err := w.DB.WithContext(ctx).Create(&tenant).Error; err != nil {
		return "", errors.New("tenant could not be created")
	}
	return fmt.Sprintf("Tenant %s created.", tenant.ID), nil
}

func (w *GormWriter) UpdateEmailType(ctx context.Context, organizationID, adminID uuid.UUID, args updateEmailTypeArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	if err := w.requireSuperAdmin(ctx, adminID); err != nil {
		return "", err
	}
	id, _ := uuid.Parse(args.EmailTypeID)
	var emailType models.EmailType
	if err := w.DB.WithContext(ctx).Where("id = ?", id).First(&emailType).Error; err != nil {
		return "", errors.New("email type not found")
	}
	updates := map[string]any{}
	if args.Name != nil {
		updates["name"] = strings.TrimSpace(*args.Name)
	}
	if args.Description != nil {
		updates["description"] = *args.Description
	}
	if args.IsActive != nil {
		updates["is_active"] = *args.IsActive
	}
	if err := w.DB.WithContext(ctx).Model(&emailType).Updates(updates).Error; err != nil {
		return "", errors.New("email type could not be updated")
	}
	return fmt.Sprintf("Email type %s updated.", emailType.ID), nil
}

func (w *GormWriter) AddEmailSuppression(ctx context.Context, organizationID, adminID uuid.UUID, args addEmailSuppressionArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	appID, err := w.requireApp(ctx, organizationID, args.AppID)
	if err != nil {
		return "", err
	}
	normalized, err := emailpkg.NormalizeSuppressionEmail(args.Email)
	if err != nil {
		return "", errors.New("email must be a valid address")
	}
	note := strings.TrimSpace(args.Note)
	var existing models.EmailSuppression
	err = w.DB.WithContext(ctx).Where("app_id = ? AND email = ?", appID, normalized).First(&existing).Error
	switch {
	case err == nil:
		if uerr := w.DB.WithContext(ctx).Model(&existing).Updates(map[string]any{
			"reason": args.Reason, "source": "ai-assistant", "note": note, "expires_at": args.ExpiresAt,
		}).Error; uerr != nil {
			return "", errors.New("suppression could not be updated")
		}
		return fmt.Sprintf("Suppression for %s updated.", normalized), nil
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return "", errors.New("suppression could not be checked")
	}
	entry := models.EmailSuppression{AppID: appID, Email: normalized, Reason: args.Reason, Source: "ai-assistant", Note: note, ExpiresAt: args.ExpiresAt}
	if err := w.DB.WithContext(ctx).Create(&entry).Error; err != nil {
		return "", errors.New("suppression could not be added")
	}
	return fmt.Sprintf("Email %s suppressed.", normalized), nil
}

func (w *GormWriter) DeleteEmailSuppression(ctx context.Context, organizationID, adminID uuid.UUID, args deleteEmailSuppressionArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	id, _ := uuid.Parse(args.SuppressionID)
	var entry models.EmailSuppression
	if err := w.DB.WithContext(ctx).Where("id = ?", id).First(&entry).Error; err != nil {
		return "", errors.New("suppression not found in the active organisation")
	}
	ok, err := w.appInOrg(ctx, organizationID, entry.AppID)
	if err != nil || !ok {
		return "", errors.New("suppression not found in the active organisation")
	}
	if err := w.DB.WithContext(ctx).Delete(&models.EmailSuppression{}, "id = ?", id).Error; err != nil {
		return "", errors.New("suppression could not be deleted")
	}
	return fmt.Sprintf("Suppression %s deleted.", entry.ID), nil
}

func (w *GormWriter) UpdateSetting(ctx context.Context, organizationID, adminID uuid.UUID, args updateSettingArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	if err := w.requireSuperAdmin(ctx, adminID); err != nil {
		return "", err
	}
	if w.Settings == nil {
		return "", errors.New("settings service is not available")
	}
	if args.Reset {
		if err := w.Settings.ResetSetting(args.Key); err != nil {
			return "", errors.New("setting could not be reset")
		}
		return fmt.Sprintf("Setting %s reset.", args.Key), nil
	}
	if err := w.Settings.UpdateSetting(args.Key, args.Value); err != nil {
		return "", errors.New("setting value is invalid")
	}
	return fmt.Sprintf("Setting %s updated.", args.Key), nil
}

func (w *GormWriter) UpdateOIDCClient(ctx context.Context, organizationID, adminID uuid.UUID, args updateOIDCClientArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	var client models.OIDCClient
	if err := w.DB.WithContext(ctx).Where("client_id = ?", strings.TrimSpace(args.ClientID)).First(&client).Error; err != nil {
		return "", errors.New("OIDC client not found in the active organisation")
	}
	ok, err := w.appInOrg(ctx, organizationID, client.AppID)
	if err != nil || !ok {
		return "", errors.New("OIDC client not found in the active organisation")
	}
	updates := map[string]any{}
	if args.Name != nil {
		updates["name"] = strings.TrimSpace(*args.Name)
	}
	if args.Description != nil {
		updates["description"] = *args.Description
	}
	if args.RedirectURIs != nil {
		updates["redirect_uris"] = *args.RedirectURIs
	}
	if args.AllowedGrantTypes != nil {
		updates["allowed_grant_types"] = *args.AllowedGrantTypes
	}
	if args.AllowedScopes != nil {
		updates["allowed_scopes"] = *args.AllowedScopes
	}
	if args.RequireConsent != nil {
		updates["require_consent"] = *args.RequireConsent
	}
	if args.IsConfidential != nil {
		updates["is_confidential"] = *args.IsConfidential
	}
	if args.PKCERequired != nil {
		updates["pkce_required"] = *args.PKCERequired
	}
	if args.IsActive != nil {
		updates["is_active"] = *args.IsActive
	}
	if err := w.DB.WithContext(ctx).Model(&client).Updates(updates).Error; err != nil {
		return "", errors.New("OIDC client metadata could not be updated")
	}
	return fmt.Sprintf("OIDC client %s updated.", client.ClientID), nil
}

func (w *GormWriter) ToggleWebhookEndpoint(ctx context.Context, organizationID, adminID uuid.UUID, args toggleWebhookEndpointArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	endpointID, _ := uuid.Parse(args.EndpointID)
	var endpoint models.WebhookEndpoint
	if err := w.DB.WithContext(ctx).Where("id = ?", endpointID).First(&endpoint).Error; err != nil {
		return "", errors.New("webhook endpoint not found in the active organisation")
	}
	ok, err := w.appInOrg(ctx, organizationID, endpoint.AppID)
	if err != nil || !ok {
		return "", errors.New("webhook endpoint not found in the active organisation")
	}
	if err := w.DB.WithContext(ctx).Model(&endpoint).Update("is_active", *args.IsActive).Error; err != nil {
		return "", errors.New("webhook endpoint could not be updated")
	}
	return fmt.Sprintf("Webhook endpoint %s active=%t.", endpoint.ID, *args.IsActive), nil
}

func (w *GormWriter) SetAuditRetention(ctx context.Context, organizationID, adminID uuid.UUID, args setAuditRetentionArgs) (string, error) {
	if err := args.validate(); err != nil {
		return "", err
	}
	if err := w.requireSuperAdmin(ctx, adminID); err != nil {
		return "", err
	}
	oldDays, newDays, err := logsvc.SaveGlobalAuditRetention(w.DB, args.Days)
	if err != nil {
		return "", errors.New("audit retention could not be updated")
	}
	return fmt.Sprintf("Global audit retention changed from %d to %d days.", oldDays, newDays), nil
}
