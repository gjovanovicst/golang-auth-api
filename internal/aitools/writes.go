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
	addWriteTool(r, "update_application",
		"Propose an application update (name and/or description only). Read-only secrets and URLs are not accepted. Requires human confirmation; no state changes until confirmed.",
		map[string]any{
			"app_id":      stringProp("Application UUID in the active organisation."),
			"name":        optionString("New application name (1-200 characters)."),
			"description": optionString("New description (optional)."),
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
