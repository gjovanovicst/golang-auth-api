// Package audit records administrative mutations in the activity log.
//
// Every successful mutating request on an admin surface (the GUI or the admin API) writes
// exactly one ADMIN_ACTION entry through AdminMutationMiddleware. The action is the HTTP
// method plus the matched route template ("PUT /gui/applications/:id") and the target is
// the concrete request path; details carry the method, route, status, the application id
// the route is scoped to (the default application otherwise) and the actor — the GUI admin
// username, or "admin-api" for a request authenticated with an admin API key.
//
// The entry never contains request bodies, so secrets (passwords, API keys, SMTP
// passwords, client secrets) cannot leak into the audit trail. Read requests and failed
// requests are not recorded; a small skip list keeps read-like POST endpoints (template
// previews, test sends, IP checks) out.
package audit

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/log"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// EventAdminAction is the activity-log event type for an administrative mutation.
const EventAdminAction = "ADMIN_ACTION"

// DefaultAppID receives entries for operations that are not scoped to one application.
const DefaultAppID = "00000000-0000-0000-0000-000000000001"

// logActivity is a seam for tests; production writes through the activity-log service.
var logActivity = func(appID uuid.UUID, eventType, ipAddress, userAgent string, details map[string]interface{}) {
	service := log.GetLogService()
	if service == nil {
		return
	}
	service.LogActivity(appID, uuid.Nil, eventType, ipAddress, userAgent, details)
}

// AdminAction writes one ADMIN_ACTION entry for the current request. appID selects the
// application whose activity log receives the entry (uuid.Nil means a global operation,
// recorded under DefaultAppID). details must not contain secrets.
func AdminAction(c *gin.Context, action string, appID uuid.UUID, target string, details map[string]interface{}) {
	actor := "admin-api"
	if raw, ok := c.Get(web.GUIAdminUsernameKey); ok {
		if username, ok := raw.(string); ok && username != "" {
			actor = username
		}
	}

	via := "api"
	if c.Request != nil && strings.HasPrefix(c.Request.URL.Path, "/gui") {
		via = "gui"
	}

	if appID == uuid.Nil {
		appID = uuid.MustParse(DefaultAppID)
	}

	payload := make(map[string]interface{}, len(details)+6)
	for key, value := range details {
		payload[key] = value
	}
	payload["admin"] = actor
	payload["action"] = action
	payload["target"] = target
	payload["app_id"] = appID.String()
	payload["via"] = via
	if raw, ok := c.Get(web.ActiveOrganizationIDKey); ok {
		if organizationID, ok := raw.(uuid.UUID); ok && organizationID != uuid.Nil {
			payload["organization_id"] = organizationID.String()
		}
	}

	logActivity(appID, EventAdminAction, c.ClientIP(), c.Request.UserAgent(), payload)
}

// AdminSSOAction records an admin GUI SSO lifecycle event (login/link success or failure)
// that arrives on a public provider callback path rather than an authenticated GUI route.
// actor must be the resolved admin username when known; callers must never pass secrets,
// raw tokens, NameIDs or provider subjects in details.
func AdminSSOAction(c *gin.Context, action, actor string, details map[string]interface{}) {
	if actor == "" {
		actor = "admin-sso"
	}
	payload := make(map[string]interface{}, len(details)+7)
	for key, value := range details {
		payload[key] = value
	}
	payload["admin"] = actor
	payload["action"] = action
	payload["target"] = c.Request.URL.Path
	payload["app_id"] = DefaultAppID
	payload["via"] = "gui"
	payload["surface"] = "admin-sso"
	logActivity(uuid.MustParse(DefaultAppID), EventAdminAction, c.ClientIP(), c.Request.UserAgent(), payload)
}

// skippedMutations are POST endpoints that only preview, test or check something and do
// not change stored state. Reads (GET/HEAD/OPTIONS) are excluded by method already.
var skippedMutations = map[string]bool{
	"POST /gui/email-templates/preview":              true,
	"POST /gui/email-templates/editor-window":        true,
	"POST /gui/ip-rules/check":                       true,
	"POST /gui/email-servers/:id/test":               true,
	"POST /gui/ai/test":                              true,
	"POST /gui/ai-operations/test":                   true,
	"POST /admin/organizations/:id/ai-settings/test": true,
	"POST /gui/assistant/conversations":              true,
	"POST /gui/assistant/conversations/:id/messages": true,
	"POST /gui/assistant/conversations/:id/cancel":   true,
	"POST /gui/assistant/actions/:id/confirm":        true,
	"POST /gui/assistant/actions/:id/cancel":         true,
	"DELETE /gui/assistant/conversations/:id":        true,
	"POST /admin/email-templates/preview":            true,
	"POST /admin/apps/:id/ip-rules/check":            true,
	"POST /admin/apps/:id/email-test":                true,
	"POST /admin/apps/:id/send-email":                true,
	"POST /admin/email-servers/:id/test":             true,
	"POST /gui/scim/targets/:id/test":                true,
	"POST /admin/scim-targets/:id/test":              true,
	"POST /gui/step-up":                              true,
	"POST /gui/step-up/2fa":                          true,
}

// RecordAIAction writes exactly one ADMIN_ACTION for a human-confirmed assistant mutation.
// The confirming HTTP route is excluded from AdminMutationMiddleware so this is the only
// audit entry. Details never contain argument values, only the canonical args hash and a
// non-secret human-readable summary.
func RecordAIAction(actor string, organizationID, appID uuid.UUID, tool, target, argsHash, summary string) {
	if actor == "" {
		actor = "admin-api"
	}
	if appID == uuid.Nil {
		appID = uuid.MustParse(DefaultAppID)
	}
	payload := map[string]interface{}{
		"admin":     actor,
		"action":    "ai:" + tool,
		"target":    target,
		"app_id":    appID.String(),
		"via":       "ai-assistant",
		"tool":      tool,
		"args_hash": argsHash,
		"summary":   summary,
		"confirmed": true,
	}
	if organizationID != uuid.Nil {
		payload["organization_id"] = organizationID.String()
	}
	logActivity(appID, EventAdminAction, "", "", payload)
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

// AdminMutationMiddleware records one ADMIN_ACTION entry after every successful mutating
// request. Attach it after the authentication middleware so the GUI admin username is in
// the context.
func AdminMutationMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isMutatingMethod(c.Request.Method) {
			c.Next()
			return
		}

		c.Next()

		if _, skipped := c.Get(web.AdminStepUpFailureKey); skipped {
			return
		}
		status := c.Writer.Status()
		if status < 200 || status >= 400 {
			return
		}

		route := c.FullPath()
		if route == "" {
			route = c.Request.URL.Path
		}
		action := c.Request.Method + " " + route
		if skippedMutations[action] {
			return
		}

		AdminAction(c, action, appIDForRequest(c), c.Request.URL.Path, map[string]interface{}{
			"method": c.Request.Method,
			"route":  route,
			"status": status,
		})
	}
}

// appIDForRequest finds the application a route is scoped to. Application-scoped groups
// carry :app_id, or use :id for /gui/applications/:id, /admin/apps/:id and
// /admin/oidc/apps/:id/*; anything else is recorded under the default application rather
// than guessing.
func appIDForRequest(c *gin.Context) uuid.UUID {
	path := c.Request.URL.Path

	if raw := c.Param("app_id"); raw != "" {
		if id, err := uuid.Parse(raw); err == nil {
			return id
		}
	}

	for _, prefix := range []string{"/gui/applications/", "/admin/apps/", "/admin/oidc/apps/"} {
		if strings.HasPrefix(path, prefix) {
			if id, err := uuid.Parse(c.Param("id")); err == nil {
				return id
			}
		}
	}

	return uuid.Nil
}
