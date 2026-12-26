package aitools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
)

type limitArgs struct {
	Limit int `json:"limit"`
}

func toolLimit(n int) int {
	if n == 0 {
		return 20
	}
	return FormatLimit(n)
}

func (r *Registry) requireReader() error {
	if r.reader == nil {
		return fmt.Errorf("read tools are not available")
	}
	return nil
}

func (r *Registry) registerReadTools() {
	r.add("list_tenants", "Read-only. List tenants in the active organisation, with names and ids. Never returns secrets.", map[string]any{
		"limit": intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listTenants)

	r.add("list_applications", "Read-only. List applications in the active organisation, optionally filtered by tenant. Returns non-secret configuration flags (2FA, passkey, magic link, login alerts) and ids.", map[string]any{
		"tenant_id": stringProp("Optional tenant UUID; must belong to the active organisation."),
		"limit":     intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listApplications)

	r.add("get_application", "Read-only. Get one application's non-secret configuration in the active organisation. Does not return OAuth client secrets, SMTP passwords or webhook signing secrets.", map[string]any{
		"app_id": stringProp("Application UUID in the active organisation."),
	}, []string{"app_id"}, r.getApplication)

	r.add("search_users", "Read-only. Search organisation users by email or name. Returns id, email, display name, active/verified flags, 2FA-enabled flag and lockout state; never password hashes, TOTP secrets, recovery codes or tokens.", map[string]any{
		"query": stringProp("Email or name fragment (case-insensitive)."),
		"limit": intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, []string{"query"}, r.searchUsers)

	r.add("get_user", "Read-only. Get one organisation user by UUID or email. Returns safe identity/status/lockout/2FA fields; never credentials, recovery codes, tokens or phone numbers.", map[string]any{
		"user_id": stringProp("User UUID (provide either user_id or email)."),
		"email":   stringProp("User email (provide either user_id or email)."),
	}, nil, r.getUser)

	r.add("list_ip_rules", "Read-only. List IP allow/block rules for applications in the active organisation, optionally for one application.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listIPRules)

	r.add("list_roles", "Read-only. List RBAC roles (and their permissions) for applications in the active organisation, optionally for one application.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listRoles)

	r.add("list_permissions", "Read-only. List the global RBAC permission catalog (resource/action pairs).", map[string]any{
		"limit": intProp("Maximum rows (default 50, max 100).", 1, 100),
	}, nil, r.listPermissions)

	r.add("list_api_keys", "Read-only. List API-key metadata for the active organisation: admin keys bound to the organisation and app keys for its applications. Returns prefixes/scopes/expiry/last-used/revocation only; never the key hash, raw key or secret.", map[string]any{
		"key_type": enumProp("Optional key type filter.", "admin", "app"),
		"limit":    intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listAPIKeys)

	r.add("list_oidc_clients", "Read-only. List OIDC client metadata for applications in the active organisation. Returns client id, redirect URIs, grants/scopes and flags; never the client secret hash.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listOIDCClients)

	r.add("list_email_servers", "Read-only. List per-application SMTP server configuration in the active organisation (host, port, sender, TLS/default/active flags, sender-check status). Never returns SMTP passwords or ingest secrets.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listEmailServers)

	r.add("list_email_suppressions", "Read-only. List email suppression entries for applications in the active organisation. Returns address, reason, source and expiry; operator notes are omitted.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listSuppressions)

	r.add("list_webhook_endpoints", "Read-only. List webhook endpoint configuration for applications in the active organisation (URL, event, retry policy, active flag). Never returns signing secrets.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listWebhookEndpoints)

	r.add("list_webhook_deliveries", "Read-only. List bounded webhook delivery metadata (event, attempt, status, latency, success, retry/dead-letter state). Payload and response bodies are never returned.", map[string]any{
		"app_id":      stringProp("Optional application UUID in the active organisation."),
		"endpoint_id": stringProp("Optional webhook endpoint UUID in the active organisation."),
		"limit":       intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listWebhookDeliveries)

	r.add("list_activity_logs", "Read-only. List recent activity-log entries for applications in the active organisation. Bounded; returns event/severity/time/app/user only; log details, user agents and request bodies are omitted.", map[string]any{
		"app_id":     stringProp("Optional application UUID in the active organisation."),
		"event_type": stringProp("Optional exact event type, e.g. USER_LOGIN."),
		"severity":   enumProp("Optional severity filter.", "CRITICAL", "IMPORTANT", "INFORMATIONAL"),
		"limit":      intProp("Maximum rows (default 20, max 50).", 1, 50),
	}, nil, r.listActivityLogs)

	r.add("get_effective_settings", "Read-only. Resolve non-sensitive effective system settings and their source (env/http/db/default). Sensitive settings (secrets, keys, credentials) are always omitted.", map[string]any{
		"category": stringProp("Optional category slug, e.g. general or jwt."),
		"limit":    intProp("Maximum settings (default 50, max 100).", 1, 100),
	}, nil, r.getEffectiveSettings)

	r.add("get_session_summary", "Read-only. Count active API sessions per application in the active organisation, optionally for one application. Never returns session ids, refresh tokens or other tokens.", map[string]any{
		"app_id": stringProp("Optional application UUID in the active organisation."),
		"limit":  intProp("Maximum applications (default 20, max 50).", 1, 50),
	}, nil, r.getSessionSummary)
}

func (r *Registry) listTenants(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args limitArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListTenants(ctx, orgID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"tenants": safeTenants(rows)}, nil
}

func (r *Registry) listApplications(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		TenantID string `json:"tenant_id"`
		Limit    int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	tenantID, err := decodeOptionalUUID(args.TenantID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	var tenant uuid.UUID
	if tenantID != nil {
		tenant = *tenantID
	}
	rows, err := r.reader.ListApplications(ctx, orgID, tenant, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"applications": safeApplications(rows)}, nil
}

func (r *Registry) getApplication(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil || appID == nil {
		return nil, fmt.Errorf("app_id is required")
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	row, err := r.reader.GetApplication(ctx, orgID, *appID)
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	if row == nil {
		return nil, fmt.Errorf("application not found in the active organisation")
	}
	return safeApplication(*row), nil
}

func (r *Registry) searchUsers(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if strings.TrimSpace(args.Query) == "" {
		return nil, fmt.Errorf("query must not be empty")
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.SearchUsers(ctx, orgID, args.Query, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"users": safeUsers(rows)}, nil
}

func (r *Registry) getUser(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		UserID string `json:"user_id"`
		Email  string `json:"email"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	userID := strings.TrimSpace(args.UserID)
	email := strings.TrimSpace(args.Email)
	if (userID == "" && email == "") || (userID != "" && email != "") {
		return nil, fmt.Errorf("provide exactly one of user_id or email")
	}
	lookup := userID
	if lookup == "" {
		lookup = email
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	row, err := r.reader.GetUser(ctx, orgID, lookup)
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	if row == nil {
		return nil, fmt.Errorf("user not found in the active organisation")
	}
	return safeUser(*row), nil
}

func (r *Registry) listIPRules(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListIPRules(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"ip_rules": safeIPRules(rows)}, nil
}

func (r *Registry) listRoles(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListRoles(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"roles": safeRoles(rows)}, nil
}

func (r *Registry) listPermissions(ctx context.Context, _, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args limitArgs
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit == 0 {
		limit = 50
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := r.reader.ListPermissions(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"permissions": safePermissions(rows)}, nil
}

func (r *Registry) listAPIKeys(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		KeyType string `json:"key_type"`
		Limit   int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if args.KeyType != "" && args.KeyType != "admin" && args.KeyType != "app" {
		return nil, fmt.Errorf("key_type must be admin or app")
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListAPIKeys(ctx, orgID, args.KeyType, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"api_keys": safeAPIKeys(rows)}, nil
}

func (r *Registry) listOIDCClients(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListOIDCClients(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"oidc_clients": safeOIDCClients(rows)}, nil
}

func (r *Registry) listEmailServers(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListEmailServers(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"email_servers": safeEmailServers(rows)}, nil
}

func (r *Registry) listSuppressions(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListSuppressions(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"email_suppressions": safeSuppressions(rows)}, nil
}

func (r *Registry) listWebhookEndpoints(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListWebhookEndpoints(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"webhook_endpoints": safeWebhookEndpoints(rows)}, nil
}

func (r *Registry) listWebhookDeliveries(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID      string `json:"app_id"`
		EndpointID string `json:"endpoint_id"`
		Limit      int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	endpointID, err := decodeOptionalUUID(args.EndpointID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListWebhookDeliveries(ctx, orgID, appID, endpointID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"webhook_deliveries": safeWebhookDeliveries(rows)}, nil
}

func (r *Registry) listActivityLogs(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID     string `json:"app_id"`
		EventType string `json:"event_type"`
		Severity  string `json:"severity"`
		Limit     int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if args.Severity != "" && args.Severity != "CRITICAL" && args.Severity != "IMPORTANT" && args.Severity != "INFORMATIONAL" {
		return nil, fmt.Errorf("severity must be CRITICAL, IMPORTANT or INFORMATIONAL")
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.ListActivityLogs(ctx, orgID, appID, strings.TrimSpace(args.EventType), args.Severity, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"activity_logs": safeActivityLogs(rows)}, nil
}

func (r *Registry) getEffectiveSettings(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		Category string `json:"category"`
		Limit    int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	limit := args.Limit
	if limit == 0 {
		limit = 50
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	rows, err := r.reader.Settings(ctx, strings.TrimSpace(args.Category))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return map[string]any{"settings": rows}, nil
}

func (r *Registry) getSessionSummary(ctx context.Context, orgID, _ uuid.UUID, raw json.RawMessage) (any, error) {
	var args struct {
		AppID string `json:"app_id"`
		Limit int    `json:"limit"`
	}
	if err := decodeArgs(raw, &args); err != nil {
		return nil, err
	}
	appID, err := decodeOptionalUUID(args.AppID)
	if err != nil {
		return nil, err
	}
	if err := r.requireReader(); err != nil {
		return nil, err
	}
	rows, err := r.reader.SessionSummary(ctx, orgID, appID, toolLimit(args.Limit))
	if err != nil {
		return nil, fmt.Errorf("query failed")
	}
	return map[string]any{"session_summary": rows}, nil
}
