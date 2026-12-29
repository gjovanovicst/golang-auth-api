package aitools

import (
	"encoding/json"
	"sort"
	"time"

	"github.com/gjovanovicst/auth_api/internal/admin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// The DTOs below are the only shapes returned by the read tools. They intentionally omit
// every credential/secret/body field present on the GORM models. Keep them allowlist-only:
// do not add a field just because the model has it.

type tenantDTO struct {
	ID             uuid.UUID `json:"id"`
	OrganizationID uuid.UUID `json:"organization_id"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type applicationDTO struct {
	ID                        uuid.UUID `json:"id"`
	TenantID                  uuid.UUID `json:"tenant_id"`
	Name                      string    `json:"name"`
	Description               string    `json:"description"`
	TwoFAEnabled              bool      `json:"two_fa_enabled"`
	TwoFARequired             bool      `json:"two_fa_required"`
	Email2FAEnabled           bool      `json:"email_2fa_enabled"`
	Passkey2FAEnabled         bool      `json:"passkey_2fa_enabled"`
	PasskeyLoginEnabled       bool      `json:"passkey_login_enabled"`
	MagicLinkEnabled          bool      `json:"magic_link_enabled"`
	LoginNotificationsEnabled bool      `json:"login_notifications_enabled"`
	SuspiciousActivityAlerts  bool      `json:"suspicious_activity_alerts"`
	SMS2FAEnabled             bool      `json:"sms_2fa_enabled"`
	TrustedDeviceEnabled      bool      `json:"trusted_device_enabled"`
	TrustedDeviceMaxDays      int       `json:"trusted_device_max_days"`
	CreatedAt                 time.Time `json:"created_at"`
	UpdatedAt                 time.Time `json:"updated_at"`
}

type userDTO struct {
	ID             uuid.UUID  `json:"id"`
	OrganizationID uuid.UUID  `json:"organization_id"`
	Email          string     `json:"email"`
	Name           string     `json:"name"`
	IsActive       bool       `json:"is_active"`
	EmailVerified  bool       `json:"email_verified"`
	TwoFAEnabled   bool       `json:"two_fa_enabled"`
	LockedAt       *time.Time `json:"locked_at,omitempty"`
	LockExpiresAt  *time.Time `json:"lock_expires_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type ipRuleDTO struct {
	ID          uuid.UUID `json:"id"`
	AppID       uuid.UUID `json:"app_id"`
	RuleType    string    `json:"rule_type"`
	MatchType   string    `json:"match_type"`
	Value       string    `json:"value"`
	Description string    `json:"description"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type permissionDTO struct {
	ID          uuid.UUID `json:"id"`
	Resource    string    `json:"resource"`
	Action      string    `json:"action"`
	Description string    `json:"description"`
}

type roleDTO struct {
	ID          uuid.UUID       `json:"id"`
	AppID       uuid.UUID       `json:"app_id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	IsSystem    bool            `json:"is_system"`
	Permissions []permissionDTO `json:"permissions"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type apiKeyDTO struct {
	ID             uuid.UUID  `json:"id"`
	KeyType        string     `json:"key_type"`
	Name           string     `json:"name"`
	Description    string     `json:"description"`
	KeyPrefix      string     `json:"key_prefix"`
	KeySuffix      string     `json:"key_suffix"`
	Scopes         string     `json:"scopes"`
	AppID          *uuid.UUID `json:"app_id,omitempty"`
	OrganizationID *uuid.UUID `json:"organization_id,omitempty"`
	ExpiresAt      *time.Time `json:"expires_at,omitempty"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
	IsRevoked      bool       `json:"is_revoked"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type oidcClientDTO struct {
	ID                uuid.UUID `json:"id"`
	AppID             uuid.UUID `json:"app_id"`
	Name              string    `json:"name"`
	Description       string    `json:"description"`
	ClientID          string    `json:"client_id"`
	RedirectURIs      string    `json:"redirect_uris"`
	AllowedGrantTypes string    `json:"allowed_grant_types"`
	AllowedScopes     string    `json:"allowed_scopes"`
	RequireConsent    bool      `json:"require_consent"`
	IsConfidential    bool      `json:"is_confidential"`
	PKCERequired      bool      `json:"pkce_required"`
	LogoURL           string    `json:"logo_url"`
	LoginTheme        string    `json:"login_theme"`
	LoginPrimaryColor string    `json:"login_primary_color"`
	IsActive          bool      `json:"is_active"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type emailServerDTO struct {
	ID                uuid.UUID  `json:"id"`
	AppID             *uuid.UUID `json:"app_id,omitempty"`
	Name              string     `json:"name"`
	SMTPHost          string     `json:"smtp_host"`
	SMTPPort          int        `json:"smtp_port"`
	FromAddress       string     `json:"from_address"`
	FromName          string     `json:"from_name"`
	UseTLS            bool       `json:"use_tls"`
	IsDefault         bool       `json:"is_default"`
	IsActive          bool       `json:"is_active"`
	SenderCheckStatus string     `json:"sender_check_status,omitempty"`
	SenderCheckedAt   *time.Time `json:"sender_checked_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

type suppressionDTO struct {
	ID        uuid.UUID  `json:"id"`
	AppID     uuid.UUID  `json:"app_id"`
	Email     string     `json:"email"`
	Reason    string     `json:"reason"`
	Source    string     `json:"source"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

type webhookEndpointDTO struct {
	ID                    uuid.UUID `json:"id"`
	AppID                 uuid.UUID `json:"app_id"`
	EventType             string    `json:"event_type"`
	URL                   string    `json:"url"`
	MaxAttempts           int       `json:"max_attempts"`
	RequestTimeoutSeconds int       `json:"request_timeout_seconds"`
	Backoff               string    `json:"backoff"`
	RetryDisabled         bool      `json:"retry_disabled"`
	IsActive              bool      `json:"is_active"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type webhookDeliveryDTO struct {
	ID           uuid.UUID  `json:"id"`
	EndpointID   uuid.UUID  `json:"endpoint_id"`
	AppID        uuid.UUID  `json:"app_id"`
	EventType    string     `json:"event_type"`
	Attempt      int        `json:"attempt"`
	StatusCode   int        `json:"status_code"`
	LatencyMs    int64      `json:"latency_ms"`
	Success      bool       `json:"success"`
	ErrorMessage string     `json:"error_message,omitempty"`
	NextRetryAt  *time.Time `json:"next_retry_at,omitempty"`
	DeadLetter   bool       `json:"dead_letter"`
	CreatedAt    time.Time  `json:"created_at"`
}

type activityLogDTO struct {
	ID        uuid.UUID `json:"id"`
	AppID     uuid.UUID `json:"app_id"`
	UserID    uuid.UUID `json:"user_id"`
	EventType string    `json:"event_type"`
	Severity  string    `json:"severity"`
	Timestamp time.Time `json:"timestamp"`
}

func safeTenants(rows []models.Tenant) []tenantDTO {
	out := make([]tenantDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, tenantDTO{ID: row.ID, OrganizationID: row.OrganizationID, Name: row.Name, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out
}

func safeApplication(row models.Application) applicationDTO {
	return applicationDTO{
		ID: row.ID, TenantID: row.TenantID, Name: row.Name, Description: row.Description,
		TwoFAEnabled: row.TwoFAEnabled, TwoFARequired: row.TwoFARequired, Email2FAEnabled: row.Email2FAEnabled,
		Passkey2FAEnabled: row.Passkey2FAEnabled, PasskeyLoginEnabled: row.PasskeyLoginEnabled,
		MagicLinkEnabled: row.MagicLinkEnabled, LoginNotificationsEnabled: row.LoginNotificationsEnabled,
		SuspiciousActivityAlerts: row.SuspiciousActivityAlerts, SMS2FAEnabled: row.SMS2FAEnabled,
		TrustedDeviceEnabled: row.TrustedDeviceEnabled, TrustedDeviceMaxDays: row.TrustedDeviceMaxDays,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func safeApplications(rows []models.Application) []applicationDTO {
	out := make([]applicationDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, safeApplication(row))
	}
	return out
}

func safeUser(row models.User) userDTO {
	return userDTO{
		ID: row.ID, OrganizationID: row.OrganizationID, Email: row.Email, Name: row.Name,
		IsActive: row.IsActive, EmailVerified: row.EmailVerified, TwoFAEnabled: row.TwoFAEnabled,
		LockedAt: row.LockedAt, LockExpiresAt: row.LockExpiresAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func safeUsers(rows []models.User) []userDTO {
	out := make([]userDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, safeUser(row))
	}
	return out
}

func safeIPRules(rows []models.IPRule) []ipRuleDTO {
	out := make([]ipRuleDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, ipRuleDTO{ID: row.ID, AppID: row.AppID, RuleType: row.RuleType, MatchType: row.MatchType,
			Value: row.Value, Description: row.Description, IsActive: row.IsActive, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out
}

func safePermission(row models.Permission) permissionDTO {
	return permissionDTO{ID: row.ID, Resource: row.Resource, Action: row.Action, Description: row.Description}
}

func safePermissions(rows []models.Permission) []permissionDTO {
	out := make([]permissionDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, safePermission(row))
	}
	return out
}

func safeRole(row models.Role) roleDTO {
	perms := make([]permissionDTO, 0, len(row.Permissions))
	for _, p := range row.Permissions {
		perms = append(perms, safePermission(p))
	}
	return roleDTO{ID: row.ID, AppID: row.AppID, Name: row.Name, Description: row.Description,
		IsSystem: row.IsSystem, Permissions: perms, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func safeRoles(rows []models.Role) []roleDTO {
	out := make([]roleDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, safeRole(row))
	}
	return out
}

func safeAPIKeys(rows []models.ApiKey) []apiKeyDTO {
	out := make([]apiKeyDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, apiKeyDTO{ID: row.ID, KeyType: row.KeyType, Name: row.Name, Description: row.Description,
			KeyPrefix: row.KeyPrefix, KeySuffix: row.KeySuffix, Scopes: row.Scopes, AppID: row.AppID,
			OrganizationID: row.OrganizationID, ExpiresAt: row.ExpiresAt, LastUsedAt: row.LastUsedAt,
			IsRevoked: row.IsRevoked, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out
}

func safeOIDCClients(rows []models.OIDCClient) []oidcClientDTO {
	out := make([]oidcClientDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, oidcClientDTO{ID: row.ID, AppID: row.AppID, Name: row.Name, Description: row.Description,
			ClientID: row.ClientID, RedirectURIs: row.RedirectURIs, AllowedGrantTypes: row.AllowedGrantTypes,
			AllowedScopes: row.AllowedScopes, RequireConsent: row.RequireConsent, IsConfidential: row.IsConfidential,
			PKCERequired: row.PKCERequired, LogoURL: row.LogoURL, LoginTheme: row.LoginTheme,
			LoginPrimaryColor: row.LoginPrimaryColor, IsActive: row.IsActive, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out
}

func safeEmailServers(rows []models.EmailServerConfig) []emailServerDTO {
	out := make([]emailServerDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, emailServerDTO{ID: row.ID, AppID: row.AppID, Name: row.Name, SMTPHost: row.SMTPHost,
			SMTPPort: row.SMTPPort, FromAddress: row.FromAddress, FromName: row.FromName, UseTLS: row.UseTLS,
			IsDefault: row.IsDefault, IsActive: row.IsActive, SenderCheckStatus: row.SenderCheckStatus,
			SenderCheckedAt: row.SenderCheckedAt, CreatedAt: row.CreatedAt})
	}
	return out
}

func safeSuppressions(rows []models.EmailSuppression) []suppressionDTO {
	out := make([]suppressionDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, suppressionDTO{ID: row.ID, AppID: row.AppID, Email: row.Email, Reason: row.Reason,
			Source: row.Source, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt})
	}
	return out
}

func safeWebhookEndpoints(rows []models.WebhookEndpoint) []webhookEndpointDTO {
	out := make([]webhookEndpointDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, webhookEndpointDTO{ID: row.ID, AppID: row.AppID, EventType: row.EventType, URL: row.URL,
			MaxAttempts: row.MaxAttempts, RequestTimeoutSeconds: row.RequestTimeoutSeconds, Backoff: row.Backoff,
			RetryDisabled: row.RetryDisabled, IsActive: row.IsActive, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out
}

func safeWebhookDeliveries(rows []models.WebhookDelivery) []webhookDeliveryDTO {
	out := make([]webhookDeliveryDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, webhookDeliveryDTO{ID: row.ID, EndpointID: row.EndpointID, AppID: row.AppID,
			EventType: row.EventType, Attempt: row.Attempt, StatusCode: row.StatusCode, LatencyMs: row.LatencyMs,
			Success: row.Success, ErrorMessage: row.ErrorMessage, NextRetryAt: row.NextRetryAt,
			DeadLetter: row.DeadLetter, CreatedAt: row.CreatedAt})
	}
	return out
}

func safeActivityLogs(rows []models.ActivityLog) []activityLogDTO {
	out := make([]activityLogDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, activityLogDTO{ID: row.ID, AppID: row.AppID, UserID: row.UserID,
			EventType: row.EventType, Severity: row.Severity, Timestamp: row.Timestamp})
	}
	return out
}

func safeSettings(categories []admin.SettingsCategory) []SettingRecord {
	result := make([]SettingRecord, 0)
	for _, cat := range categories {
		for _, setting := range cat.Settings {
			if setting.Definition.Sensitive {
				continue
			}
			result = append(result, SettingRecord{
				Key: setting.Definition.Key, Value: setting.Value, Source: string(setting.Source),
				Category: cat.Slug, Label: setting.Definition.Label,
				Description: setting.Definition.Description,
			})
		}
	}
	return result
}

// ─── AI operations diagnostics DTOs ───────────────────────────────────────────────────

type ssoDomainDTO struct {
	ID         uuid.UUID  `json:"id"`
	Domain     string     `json:"domain"`
	Verified   bool       `json:"verified"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type ssoProviderDTO struct {
	ID                  uuid.UUID `json:"id"`
	Kind                string    `json:"kind"`
	Name                string    `json:"name"`
	Enabled             bool      `json:"enabled"`
	JITEnabled          bool      `json:"jit_enabled"`
	AllowedEmailDomains []string  `json:"allowed_email_domains"`
	OIDCIssuer          string    `json:"oidc_issuer,omitempty"`
	OIDCClientID        string    `json:"oidc_client_id,omitempty"`
	OIDCScopes          []string  `json:"oidc_scopes,omitempty"`
	SAMLIdPEntityID     string    `json:"saml_idp_entity_id,omitempty"`
	SAMLSsoURL          string    `json:"saml_sso_url,omitempty"`
	SAMLSloURL          string    `json:"saml_slo_url,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

type ssoPolicyDTO struct {
	ID        uuid.UUID  `json:"id"`
	AppID     *uuid.UUID `json:"app_id,omitempty"`
	Mode      string     `json:"mode"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type scimTokenDTO struct {
	ID          uuid.UUID  `json:"id"`
	Label       string     `json:"label"`
	TokenPrefix string     `json:"token_prefix"`
	CreatedBy   string     `json:"created_by"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

type scimFailureDTO struct {
	Timestamp time.Time `json:"timestamp"`
	Operation string    `json:"operation,omitempty"`
	Status    int       `json:"status,omitempty"`
	SCIMType  string    `json:"scim_type,omitempty"`
	Actor     string    `json:"actor,omitempty"`
}

type aiBudgetDTO struct {
	DailyTokens             int64  `json:"daily_tokens"`
	DailyLimit              int64  `json:"daily_limit"`
	MonthlyTokens           int64  `json:"monthly_tokens"`
	MonthlyLimit            int64  `json:"monthly_limit"`
	PerAdminDailyLimit      int64  `json:"per_admin_daily_limit"`
	WarningThresholdPercent int    `json:"warning_threshold_percent"`
	Warning                 string `json:"warning,omitempty"`
}

type aiUsageTotalsDTO struct {
	InputTokens     int64 `json:"input_tokens"`
	OutputTokens    int64 `json:"output_tokens"`
	EstimatedTokens int64 `json:"estimated_tokens"`
	TotalTokens     int64 `json:"total_tokens"`
	Messages        int64 `json:"messages"`
}

type aiUsageAdminDTO struct {
	AdminID         uuid.UUID `json:"admin_id"`
	AdminUsername   string    `json:"admin_username"`
	InputTokens     int64     `json:"input_tokens"`
	OutputTokens    int64     `json:"output_tokens"`
	EstimatedTokens int64     `json:"estimated_tokens"`
	TotalTokens     int64     `json:"total_tokens"`
	Messages        int64     `json:"messages"`
}

type aiUsageProviderDTO struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
	Messages        int64  `json:"messages"`
}

type aiStatusDTO struct {
	Available      bool                 `json:"available"`
	Enabled        bool                 `json:"enabled"`
	ProviderSource string               `json:"provider_source,omitempty"`
	Provider       string               `json:"provider,omitempty"`
	Model          string               `json:"model,omitempty"`
	Reason         string               `json:"reason,omitempty"`
	Warning        string               `json:"warning,omitempty"`
	Budget         aiBudgetDTO          `json:"budget"`
	Monthly        aiUsageTotalsDTO     `json:"monthly_usage"`
	Admins         []aiUsageAdminDTO    `json:"admins"`
	Providers      []aiUsageProviderDTO `json:"providers"`
}

func safeJSONStringList(raw []byte) []string {
	var values []string
	if len(raw) > 0 && json.Unmarshal(raw, &values) == nil {
		return values
	}
	return []string{}
}

func safeSSODomains(rows []models.OrganizationDomain) []ssoDomainDTO {
	out := make([]ssoDomainDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, ssoDomainDTO{ID: row.ID, Domain: row.Domain, Verified: row.VerifiedAt != nil, VerifiedAt: row.VerifiedAt, CreatedAt: row.CreatedAt})
	}
	return out
}

func safeSSOProviders(rows []models.OrganizationSSOProvider) []ssoProviderDTO {
	out := make([]ssoProviderDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, ssoProviderDTO{
			ID: row.ID, Kind: row.Kind, Name: row.Name, Enabled: row.Enabled, JITEnabled: row.JITEnabled,
			AllowedEmailDomains: safeJSONStringList(row.AllowedEmailDomains),
			OIDCIssuer:          row.OIDCIssuer, OIDCClientID: row.OIDCClientID, OIDCScopes: safeJSONStringList(row.OIDCScopes),
			SAMLIdPEntityID: row.SAMLIdPEntityID, SAMLSsoURL: row.SAMLSsoURL, SAMLSloURL: row.SAMLSloURL,
			CreatedAt: row.CreatedAt,
		})
	}
	return out
}

func safeSSOPolicies(rows []models.OrganizationSSOPolicy) []ssoPolicyDTO {
	out := make([]ssoPolicyDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, ssoPolicyDTO{ID: row.ID, AppID: row.AppID, Mode: row.Mode, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt})
	}
	return out
}

func safeSCIMTokens(rows []models.SCIMToken) []scimTokenDTO {
	out := make([]scimTokenDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, scimTokenDTO{ID: row.ID, Label: row.Label, TokenPrefix: row.TokenPrefix, CreatedBy: row.CreatedBy, LastUsedAt: row.LastUsedAt, RevokedAt: row.RevokedAt, CreatedAt: row.CreatedAt})
	}
	return out
}

func safeSCIMFailures(rows []SCIMFailureRecord, limit int) []scimFailureDTO {
	if limit <= 0 || limit > len(rows) {
		limit = len(rows)
	}
	out := make([]scimFailureDTO, 0, limit)
	for _, row := range rows[:limit] {
		out = append(out, scimFailureDTO{Timestamp: row.Timestamp, Operation: row.Operation, Status: row.Status, SCIMType: row.SCIMType, Actor: row.Actor})
	}
	return out
}

func safeAIOperationsStatus(record AIOperationsStatus, limit int) aiStatusDTO {
	if limit <= 0 {
		limit = 10
	}
	out := aiStatusDTO{
		Available: record.Status.Available, Enabled: record.Status.Enabled,
		ProviderSource: record.Status.ProviderSource, Provider: record.Status.Provider, Model: record.Status.Model,
		Reason: record.Status.Reason, Warning: record.Status.Warning,
		Budget: aiBudgetDTO{
			DailyTokens: record.Budget.DailyTokens, DailyLimit: record.Budget.DailyLimit,
			MonthlyTokens: record.Budget.MonthlyTokens, MonthlyLimit: record.Budget.MonthlyLimit,
			PerAdminDailyLimit: record.Budget.PerAdminDailyLimit, WarningThresholdPercent: record.Budget.WarningThresholdPercent,
			Warning: record.Budget.Warning,
		},
		Monthly: aiUsageTotalsDTO{
			InputTokens: record.Usage.Totals.InputTokens, OutputTokens: record.Usage.Totals.OutputTokens,
			EstimatedTokens: record.Usage.Totals.EstimatedTokens,
			TotalTokens:     record.Usage.Totals.InputTokens + record.Usage.Totals.OutputTokens,
			Messages:        record.Usage.Totals.Messages,
		},
		Admins:    make([]aiUsageAdminDTO, 0, minInt(limit, len(record.Usage.Admins))),
		Providers: make([]aiUsageProviderDTO, 0, minInt(limit, len(record.Usage.Providers))),
	}
	admins := make([]aiUsageAdminDTO, 0, len(record.Usage.Admins))
	for _, row := range record.Usage.Admins {
		admins = append(admins, aiUsageAdminDTO{
			AdminID: row.AdminID, AdminUsername: row.AdminUsername, InputTokens: row.InputTokens,
			OutputTokens: row.OutputTokens, EstimatedTokens: row.EstimatedTokens,
			TotalTokens: row.InputTokens + row.OutputTokens, Messages: row.Messages,
		})
	}
	sort.Slice(admins, func(i, j int) bool { return admins[i].TotalTokens > admins[j].TotalTokens })
	if len(admins) > limit {
		admins = admins[:limit]
	}
	out.Admins = admins
	providers := make([]aiUsageProviderDTO, 0, len(record.Usage.Providers))
	for _, row := range record.Usage.Providers {
		providers = append(providers, aiUsageProviderDTO{
			Provider: row.Provider, Model: row.Model, InputTokens: row.InputTokens,
			OutputTokens: row.OutputTokens, EstimatedTokens: row.EstimatedTokens,
			TotalTokens: row.InputTokens + row.OutputTokens, Messages: row.Messages,
		})
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].TotalTokens > providers[j].TotalTokens })
	if len(providers) > limit {
		providers = providers[:limit]
	}
	out.Providers = providers
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
