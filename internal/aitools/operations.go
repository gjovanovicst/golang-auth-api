package aitools

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

func (r *Registry) registerOperationsTools() {
	r.add("get_sso_status", "Read-only. Summarise the active organisation's SSO operations: verified/claimed email domains, OIDC/SAML provider metadata (kind, name, enabled, JIT, allowed domains, issuer/client id), and optional/required SSO policies. Never returns client secrets, SAML metadata XML, signing certificates or verification tokens.", map[string]any{
		"limit": intProp("Maximum rows per section (default 20, max 50).", 1, 50),
	}, nil, r.getSSOStatus)

	r.add("get_scim_status", "Read-only. Summarise SCIM provisioning: token metadata (label/prefix/last-used/revoked, never the hash), provisioned user/group counts, and recorded provisioning failures (operation/status/scimType, never request bodies or tokens).", map[string]any{
		"limit": intProp("Maximum tokens/failures (default 20, max 50).", 1, 50),
	}, nil, r.getSCIMStatus)

	r.add("get_ai_status", "Read-only. Return the effective AI provider source/model/availability, current organisation daily/monthly budget state and warning, and current-month token usage totals with top admin/provider breakdowns. Never returns API keys, prompts, message content or provider credentials.", map[string]any{
		"limit": intProp("Maximum admin/provider rows (default 10, max 20).", 1, 20),
	}, nil, r.getAIStatus)
}

func (r *Registry) getSSOStatus(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args limitArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	limit := toolLimit(args.Limit)
	domains, err := r.reader.ListOrganizationDomains(ctx, orgID, limit)
	if err != nil {
		return nil, err
	}
	providers, err := r.reader.ListOrganizationSSOProviders(ctx, orgID, limit)
	if err != nil {
		return nil, err
	}
	policies, err := r.reader.ListOrganizationSSOPolicies(ctx, orgID, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"domains":   safeSSODomains(domains),
		"providers": safeSSOProviders(providers),
		"policies":  safeSSOPolicies(policies),
	}, nil
}

func (r *Registry) getSCIMStatus(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args limitArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	limit := toolLimit(args.Limit)
	tokens, err := r.reader.ListSCIMTokens(ctx, orgID, limit)
	if err != nil {
		return nil, err
	}
	counts, err := r.reader.SCIMResourceCounts(ctx, orgID)
	if err != nil {
		return nil, err
	}
	failures, err := r.reader.ListSCIMFailures(ctx, orgID, limit)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"tokens":   safeSCIMTokens(tokens),
		"counts":   counts,
		"failures": safeSCIMFailures(failures, limit),
	}, nil
}

func (r *Registry) getAIStatus(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args limitArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > 20 {
		limit = 20
	}
	record, err := r.reader.AIOperationsStatus(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ai": safeAIOperationsStatus(record, limit)}, nil
}
