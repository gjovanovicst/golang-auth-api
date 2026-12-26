package aitools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/google/uuid"
)

type writeToolSpec struct {
	definition ai.ToolDefinition
	propose    func(raw json.RawMessage, organizationID, adminID uuid.UUID) (assistant.ActionProposal, error)
	execute    func(ctx context.Context, writer *GormWriter, organizationID, adminID uuid.UUID, raw json.RawMessage) (string, error)
}

type writeProposalInfo struct {
	summary          string
	target           string
	appID            *uuid.UUID
	requiresTyped    bool
	confirmationWord string
}

func addWriteTool[T any](r *Registry, name, description string, properties map[string]any, required []string,
	parse func(json.RawMessage) (T, error),
	info func(T) writeProposalInfo,
	execute func(context.Context, *GormWriter, uuid.UUID, uuid.UUID, T) (string, error)) {
	definition := ai.ToolDefinition{Name: name, Description: description, Parameters: objectSchema(properties, required...)}
	spec := writeToolSpec{
		definition: definition,
		propose: func(raw json.RawMessage, organizationID, adminID uuid.UUID) (assistant.ActionProposal, error) {
			args, err := parse(raw)
			if err != nil {
				return assistant.ActionProposal{}, err
			}
			meta := info(args)
			canonical, err := json.Marshal(args)
			if err != nil {
				return assistant.ActionProposal{}, fmt.Errorf("invalid tool arguments")
			}
			proposal := assistant.ActionProposal{
				Tool: name, Summary: meta.summary, Target: meta.target, AppID: meta.appID,
				Args: canonical, RequiresTypedConfirmation: meta.requiresTyped,
				ConfirmationWord: meta.confirmationWord,
			}
			if proposal.RequiresTypedConfirmation && proposal.ConfirmationWord == "" {
				proposal.ConfirmationWord = assistant.ActionDeleteWord
			}
			return proposal, nil
		},
		execute: func(ctx context.Context, writer *GormWriter, organizationID, adminID uuid.UUID, raw json.RawMessage) (string, error) {
			args, err := parse(raw)
			if err != nil {
				return "", err
			}
			return execute(ctx, writer, organizationID, adminID, args)
		},
	}
	r.writes[name] = spec
	r.writeOrder = append(r.writeOrder, name)
}

// IsWriteTool reports whether name is an allowlisted write tool.
func (r *Registry) IsWriteTool(name string) bool {
	_, ok := r.writes[name]
	return ok
}

// ProposeWrite validates a write-tool call and returns a pending-action proposal; it never
// calls the mutation.
func (r *Registry) ProposeWrite(_ context.Context, call ai.ToolCall, adminID, organizationID, _ uuid.UUID, _ string) (assistant.ActionProposal, error) {
	spec, ok := r.writes[call.Name]
	if !ok {
		return assistant.ActionProposal{}, fmt.Errorf("unknown write tool")
	}
	return spec.propose(call.Arguments, organizationID, adminID)
}

// ExecuteWrite runs a previously confirmed write tool. Only assistant.Service calls this
// after claiming the pending action.
func (r *Registry) ExecuteWrite(ctx context.Context, call ai.ToolCall, organizationID, adminID uuid.UUID) (string, error) {
	spec, ok := r.writes[call.Name]
	if !ok {
		return "", fmt.Errorf("unknown write tool")
	}
	if r.writer == nil {
		return "", fmt.Errorf("write tools are not available")
	}
	return spec.execute(ctx, r.writer, organizationID, adminID, call.Arguments)
}

func optionString(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func optionBool(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func (r *Registry) registerWriteTools() {
	addWriteTool(r, "create_application",
		"Propose creating an application in a tenant of the active organisation (name, description, frontend URL, 2FA/login flags, optional OIDC enable). Seeds the default RBAC roles. Secret fields are not accepted. Requires human confirmation.",
		map[string]any{
			"tenant_id":               stringProp("Tenant UUID in the active organisation."),
			"name":                    stringProp("Application name (1-200 characters)."),
			"description":             optionString("Optional description."),
			"frontend_url":            optionString("Frontend base URL, e.g. https://app.example.com."),
			"two_fa_issuer_name":      optionString("Optional 2FA issuer name."),
			"two_fa_enabled":          optionBool("Allow 2FA (default true)."),
			"two_fa_required":         optionBool("Require 2FA for all users."),
			"email_2fa_enabled":       optionBool("Allow email 2FA."),
			"passkey_2fa_enabled":     optionBool("Allow passkey as 2FA."),
			"passkey_login_enabled":   optionBool("Allow passwordless passkey login."),
			"magic_link_enabled":      optionBool("Allow magic-link login."),
			"sms_2fa_enabled":         optionBool("Allow SMS recovery/2FA."),
			"trusted_device_enabled":  optionBool("Allow trusted devices."),
			"trusted_device_max_days": intProp("Trusted device lifetime in days (1-3650).", 1, 3650),
			"oidc_enabled":            optionBool("Enable the OIDC provider for this application."),
		}, []string{"tenant_id", "name"},
		func(raw json.RawMessage) (createApplicationArgs, error) {
			var args createApplicationArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args createApplicationArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Create application " + args.Name + " in tenant " + args.TenantID, target: "tenant:" + args.TenantID + "/application"}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args createApplicationArgs) (string, error) {
			return w.CreateApplication(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "update_application",
		"Propose a safe application configuration update: name/description, frontend URL, login/2FA flags, password policy (PW fields), token TTLs, rate limits, audit retention, login branding, OIDC enabled/TTL/issuer and brute-force settings (captcha site key only). Never accepts secrets (SMTP/DSN/ingestion, captcha secret, OIDC keys, OAuth secrets). Requires human confirmation.",
		map[string]any{
			"app_id":                      stringProp("Application UUID in the active organisation."),
			"name":                        optionString("New application name (1-200 characters)."),
			"description":                 optionString("New description."),
			"frontend_url":                optionString("Frontend base URL."),
			"two_fa_issuer_name":          optionString("2FA issuer name."),
			"two_fa_enabled":              optionBool("Allow 2FA."),
			"two_fa_required":             optionBool("Require 2FA."),
			"email_2fa_enabled":           optionBool("Allow email 2FA."),
			"passkey_2fa_enabled":         optionBool("Allow passkey as 2FA."),
			"passkey_login_enabled":       optionBool("Allow passwordless passkey login."),
			"magic_link_enabled":          optionBool("Allow magic-link login."),
			"two_fa_methods":              optionString("Comma-separated 2FA methods (totp,email,passkey)."),
			"login_notifications_enabled": optionBool("Send login notifications."),
			"suspicious_activity_alerts":  optionBool("Send suspicious-activity alerts."),
			"sms_2fa_enabled":             optionBool("Allow SMS recovery/2FA."),
			"trusted_device_enabled":      optionBool("Allow trusted devices."),
			"trusted_device_max_days":     intProp("Trusted device lifetime in days.", 1, 3650),
			"bf_lockout_enabled":          optionBool("Override brute-force lockout."),
			"bf_lockout_threshold":        intProp("Failed attempts before lockout.", 1, 1000),
			"bf_lockout_durations":        optionString("Comma-separated lockout durations (e.g. 15m,30m,1h)."),
			"bf_lockout_window":           optionString("Lockout sliding window (e.g. 15m)."),
			"bf_lockout_tier_ttl":         optionString("Lockout tier persistence TTL (e.g. 24h)."),
			"bf_delay_enabled":            optionBool("Override progressive delay."),
			"bf_delay_start_after":        intProp("Failures before delay starts.", 1, 1000),
			"bf_delay_max_seconds":        intProp("Maximum delay in seconds.", 1, 3600),
			"bf_delay_tier_ttl":           optionString("Delay tier persistence TTL (e.g. 24h)."),
			"bf_captcha_enabled":          optionBool("Override CAPTCHA."),
			"bf_captcha_site_key":         optionString("Public CAPTCHA site key (never the secret key)."),
			"bf_captcha_threshold":        intProp("Failures before CAPTCHA.", 1, 1000),
			"rl_login_per_min":            intProp("Login rate limit override (0 = default).", 0, 100000),
			"rl_register_per_min":         intProp("Registration rate limit override (0 = default).", 0, 100000),
			"rl_2fa_per_min":              intProp("2FA rate limit override (0 = default).", 0, 100000),
			"rl_api_per_min":              intProp("API rate limit override (0 = default).", 0, 100000),
			"audit_retention_days":        intProp("Per-app audit retention in days (1-3650).", 1, 3650),
			"reset_password_path":         optionString("Reset link path suffix."),
			"magic_link_path":             optionString("Magic-link path suffix."),
			"verify_email_path":           optionString("Email-verification path suffix."),
			"oidc_enabled":                optionBool("Enable the OIDC provider."),
			"oidc_id_token_ttl":           intProp("OIDC ID-token TTL in seconds.", 1, 86400),
			"oidc_issuer_url":             optionString("Optional OIDC issuer URL override."),
			"login_logo_url":              optionString("Login page logo URL."),
			"login_theme":                 enumProp("OIDC login theme.", "auto", "light", "dark"),
			"login_primary_color":         optionString("Login primary color (hex)."),
			"login_secondary_color":       optionString("Login secondary color (hex)."),
			"login_display_name":          optionString("Login display name."),
			"pw_min_length":               intProp("Minimum PW length.", 1, 1024),
			"pw_max_length":               intProp("Maximum PW length.", 1, 1024),
			"pw_require_upper":            optionBool("Require uppercase in PW."),
			"pw_require_lower":            optionBool("Require lowercase in PW."),
			"pw_require_digit":            optionBool("Require a digit in PW."),
			"pw_require_symbol":           optionBool("Require a symbol in PW."),
			"pw_history_count":            intProp("PW history entries.", 0, 100),
			"pw_max_age_days":             intProp("PW maximum age in days (0 = never).", 0, 3650),
			"pw_breach_check_enabled":     optionBool("Enable breached-PW screening."),
			"pw_breach_min_count":         intProp("Minimum breach count.", 1, 1000000),
			"access_token_ttl_minutes":    intProp("Access token TTL override in minutes.", 0, 525600),
			"refresh_token_ttl_hours":     intProp("Refresh token TTL override in hours.", 0, 876000),
		}, []string{"app_id"},
		func(raw json.RawMessage) (updateApplicationArgs, error) {
			var args updateApplicationArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args updateApplicationArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Update application " + args.AppID, target: "application:" + args.AppID, appID: parseUUIDPtr(args.AppID)}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args updateApplicationArgs) (string, error) {
			return w.UpdateApplication(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "create_ip_rule",
		"Propose creating an IP allow/block rule for an application in the active organisation. Requires human confirmation.",
		map[string]any{
			"app_id":      stringProp("Application UUID in the active organisation."),
			"rule_type":   enumProp("Allow or block.", "allow", "block"),
			"match_type":  enumProp("Match type.", "ip", "cidr", "country"),
			"value":       stringProp("IP address, CIDR or ISO country code."),
			"description": stringProp("Optional description."),
			"is_active":   optionBool("Whether the rule is active (default true)."),
		}, []string{"app_id", "rule_type", "match_type", "value"},
		func(raw json.RawMessage) (createIPRuleArgs, error) {
			var args createIPRuleArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args createIPRuleArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Create IP rule " + args.RuleType + " " + args.Value + " for app " + args.AppID,
				target: "application:" + args.AppID + "/ip-rule", appID: parseUUIDPtr(args.AppID)}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args createIPRuleArgs) (string, error) {
			return w.CreateIPRule(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "delete_ip_rule",
		"Propose deleting an IP rule in the active organisation. Destructive: requires human confirmation and typing DELETE.",
		map[string]any{"rule_id": stringProp("IP rule UUID.")}, []string{"rule_id"},
		func(raw json.RawMessage) (deleteIPRuleArgs, error) {
			var args deleteIPRuleArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args deleteIPRuleArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Delete IP rule " + args.RuleID, target: "ip-rule:" + args.RuleID, requiresTyped: true, confirmationWord: assistant.ActionDeleteWord}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args deleteIPRuleArgs) (string, error) {
			return w.DeleteIPRule(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "unlock_user",
		"Propose unlocking a locked user in the active organisation. Requires human confirmation.",
		map[string]any{"user_id": stringProp("User UUID in the active organisation.")}, []string{"user_id"},
		func(raw json.RawMessage) (unlockUserArgs, error) {
			var args unlockUserArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args unlockUserArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Unlock user " + args.UserID, target: "user:" + args.UserID}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args unlockUserArgs) (string, error) {
			return w.UnlockUser(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "create_role",
		"Propose creating an RBAC role for an application in the active organisation. Requires human confirmation.",
		map[string]any{
			"app_id":      stringProp("Application UUID in the active organisation."),
			"name":        stringProp("Role name (1-100 characters)."),
			"description": stringProp("Optional description."),
		}, []string{"app_id", "name"},
		func(raw json.RawMessage) (createRoleArgs, error) {
			var args createRoleArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args createRoleArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Create role " + args.Name + " for app " + args.AppID, target: "application:" + args.AppID + "/role", appID: parseUUIDPtr(args.AppID)}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args createRoleArgs) (string, error) {
			return w.CreateRole(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "create_tenant",
		"Propose creating a tenant in the active organisation. Requires human confirmation.",
		map[string]any{"name": stringProp("Tenant name (1-150 characters).")}, []string{"name"},
		func(raw json.RawMessage) (createTenantArgs, error) {
			var args createTenantArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args createTenantArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Create tenant " + args.Name, target: "tenant:new"}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args createTenantArgs) (string, error) {
			return w.CreateTenant(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "update_email_type",
		"Propose updating a global email type (name, description or active flag). Requires super-admin and human confirmation; body templates and credentials are outside this tool.",
		map[string]any{
			"email_type_id": stringProp("Email type UUID."),
			"name":          optionString("New name (1-100 characters)."),
			"description":   optionString("New description."),
			"is_active":     optionBool("Whether the type is active."),
		}, []string{"email_type_id"},
		func(raw json.RawMessage) (updateEmailTypeArgs, error) {
			var args updateEmailTypeArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args updateEmailTypeArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Update email type " + args.EmailTypeID, target: "email-type:" + args.EmailTypeID}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args updateEmailTypeArgs) (string, error) {
			return w.UpdateEmailType(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "add_email_suppression",
		"Propose suppressing an email address for an application in the active organisation. Requires human confirmation; the address is normalised and validated.",
		map[string]any{
			"app_id":     stringProp("Application UUID in the active organisation."),
			"email":      stringProp("Email address or Name <addr>."),
			"reason":     enumProp("Suppression reason.", "hard_bounce", "soft_bounce", "complaint", "manual"),
			"note":       optionString("Optional operator note."),
			"expires_at": optionString("Optional RFC3339 expiry timestamp."),
		}, []string{"app_id", "email", "reason"},
		func(raw json.RawMessage) (addEmailSuppressionArgs, error) {
			var args addEmailSuppressionArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args addEmailSuppressionArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Suppress " + args.Email + " for app " + args.AppID, target: "application:" + args.AppID + "/suppression", appID: parseUUIDPtr(args.AppID)}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args addEmailSuppressionArgs) (string, error) {
			return w.AddEmailSuppression(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "delete_email_suppression",
		"Propose deleting an email suppression in the active organisation. Destructive: requires human confirmation and typing DELETE.",
		map[string]any{"suppression_id": stringProp("Suppression UUID.")}, []string{"suppression_id"},
		func(raw json.RawMessage) (deleteEmailSuppressionArgs, error) {
			var args deleteEmailSuppressionArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args deleteEmailSuppressionArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Delete suppression " + args.SuppressionID, target: "suppression:" + args.SuppressionID, requiresTyped: true, confirmationWord: assistant.ActionDeleteWord}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args deleteEmailSuppressionArgs) (string, error) {
			return w.DeleteEmailSuppression(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "update_setting",
		"Propose updating or resetting a safe, non-sensitive DB-backed system setting from the allowlist. Requires super-admin and human confirmation; secret settings are rejected.",
		map[string]any{
			"key":   stringProp("Setting key from the safe allowlist."),
			"value": optionString("New value (omit when reset=true)."),
			"reset": optionBool("Reset the DB override to the default."),
		}, []string{"key"},
		func(raw json.RawMessage) (updateSettingArgs, error) {
			var args updateSettingArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args updateSettingArgs) writeProposalInfo {
			action := "Update"
			if args.Reset {
				action = "Reset"
			}
			return writeProposalInfo{summary: action + " setting " + args.Key, target: "setting:" + args.Key}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args updateSettingArgs) (string, error) {
			return w.UpdateSetting(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "create_oidc_client",
		"Propose creating a public PKCE OIDC client for an application in the active organisation (no client secret is accepted or returned; confidential clients remain a human GUI operation). Requires human confirmation.",
		map[string]any{
			"app_id":              stringProp("Application UUID in the active organisation."),
			"name":                stringProp("Client display name."),
			"description":         optionString("Optional description."),
			"redirect_uris":       stringProp(`JSON array of redirect URIs, e.g. ["https://app.example.com/callback"].`),
			"allowed_grant_types": optionString("Optional comma-separated grants (default authorization_code,refresh_token)."),
			"allowed_scopes":      optionString("Optional comma-separated scopes (default openid profile email)."),
			"require_consent":     optionBool("Show the consent screen (default true)."),
			"logo_url":            optionString("Optional client logo URL."),
			"login_theme":         enumProp("Login theme.", "auto", "light", "dark"),
			"login_primary_color": optionString("Optional login primary color."),
		}, []string{"app_id", "name", "redirect_uris"},
		func(raw json.RawMessage) (createOIDCClientArgs, error) {
			var args createOIDCClientArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args createOIDCClientArgs) writeProposalInfo {
			summary := "Create public PKCE OIDC client " + args.Name + " for app " + args.AppID
			return writeProposalInfo{summary: summary, target: "application:" + args.AppID + "/oidc-client", appID: parseUUIDPtr(args.AppID)}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args createOIDCClientArgs) (string, error) {
			return w.CreateOIDCClient(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "update_oidc_client",
		"Propose updating non-secret OIDC client metadata (name, redirect URIs, grants, scopes, consent/confidential/PKCE/active flags). Secret creation/rotation is never available to the assistant. Requires human confirmation.",
		map[string]any{
			"client_id":           stringProp("Public OIDC client id."),
			"name":                optionString("New client name."),
			"description":         optionString("New description."),
			"redirect_uris":       optionString("JSON array of redirect URIs."),
			"allowed_grant_types": optionString("Comma-separated grant types."),
			"allowed_scopes":      optionString("Comma-separated scopes."),
			"require_consent":     optionBool("Require consent."),
			"is_confidential":     optionBool("Confidential client flag."),
			"pkce_required":       optionBool("Require PKCE."),
			"is_active":           optionBool("Active flag."),
		}, []string{"client_id"},
		func(raw json.RawMessage) (updateOIDCClientArgs, error) {
			var args updateOIDCClientArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args updateOIDCClientArgs) writeProposalInfo {
			return writeProposalInfo{summary: "Update OIDC client metadata " + args.ClientID, target: "oidc-client:" + args.ClientID}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args updateOIDCClientArgs) (string, error) {
			return w.UpdateOIDCClient(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "toggle_webhook_endpoint",
		"Propose enabling or disabling a webhook endpoint in the active organisation (metadata only). Signing-secret rotation is not available to the assistant. Requires human confirmation.",
		map[string]any{
			"endpoint_id": stringProp("Webhook endpoint UUID."),
			"is_active":   optionBool("Whether the endpoint is active."),
		}, []string{"endpoint_id", "is_active"},
		func(raw json.RawMessage) (toggleWebhookEndpointArgs, error) {
			var args toggleWebhookEndpointArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args toggleWebhookEndpointArgs) writeProposalInfo {
			return writeProposalInfo{summary: fmt.Sprintf("Set webhook endpoint %s active=%t", args.EndpointID, args.IsActive != nil && *args.IsActive), target: "webhook:" + args.EndpointID}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args toggleWebhookEndpointArgs) (string, error) {
			return w.ToggleWebhookEndpoint(ctx, orgID, adminID, args)
		})

	addWriteTool(r, "set_audit_retention",
		"Propose changing the global audit-retention preset in days. Requires super-admin and human confirmation.",
		map[string]any{"days": intProp("Retention days (1-3650).", 1, 3650)}, []string{"days"},
		func(raw json.RawMessage) (setAuditRetentionArgs, error) {
			var args setAuditRetentionArgs
			if err := decodeArgs(raw, &args); err != nil {
				return args, err
			}
			return args, args.validate()
		},
		func(args setAuditRetentionArgs) writeProposalInfo {
			return writeProposalInfo{summary: fmt.Sprintf("Set global audit retention to %d days", args.Days), target: "setting:" + "AUDIT_RETENTION_DAYS"}
		},
		func(ctx context.Context, w *GormWriter, orgID, adminID uuid.UUID, args setAuditRetentionArgs) (string, error) {
			return w.SetAuditRetention(ctx, orgID, adminID, args)
		})
}

func parseUUIDPtr(raw string) *uuid.UUID {
	if id, err := uuid.Parse(raw); err == nil {
		return &id
	}
	return nil
}
