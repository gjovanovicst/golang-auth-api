package aitools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/admin"
	emailpkg "github.com/gjovanovicst/auth_api/internal/email"
	logsvc "github.com/gjovanovicst/auth_api/internal/log"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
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
}

type updateApplicationArgs struct {
	AppID       string  `json:"app_id"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

func (a updateApplicationArgs) validate() error {
	if _, err := uuid.Parse(a.AppID); err != nil {
		return errors.New("app_id must be a UUID")
	}
	if a.Name == nil && a.Description == nil {
		return errors.New("name or description is required")
	}
	if a.Name != nil {
		trimmed := strings.TrimSpace(*a.Name)
		if trimmed == "" || len([]rune(trimmed)) > 200 {
			return errors.New("name must be 1-200 characters")
		}
	}
	if a.Description != nil && len([]rune(*a.Description)) > 2000 {
		return errors.New("description must be at most 2000 characters")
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
	if args.Name != nil {
		updates["name"] = strings.TrimSpace(*args.Name)
	}
	if args.Description != nil {
		updates["description"] = *args.Description
	}
	if err := w.DB.WithContext(ctx).Model(&models.Application{}).Where("id = ?", appID).Updates(updates).Error; err != nil {
		return "", errors.New("application could not be updated")
	}
	return fmt.Sprintf("Application %s updated.", appID), nil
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
