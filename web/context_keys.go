package web

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// Context keys used by GUI middleware and handlers.
// Defined here (in the web package) to avoid import cycles between
// the middleware and admin packages.

const (
	// AdminSessionCookie is the name of the HTTP-only cookie for admin GUI sessions.
	AdminSessionCookie = "admin_session"

	// AdminActiveOrgCookie stores the selected organization id for the admin GUI.
	// The server validates the value against existing organizations on every request;
	// a stale or unknown value falls back to the default organization.
	AdminActiveOrgCookie = "gui_active_org"

	// AdminOrganizationHeader is the optional header that scopes an admin API request to
	// one organization. Super-admin keys may pass it; org-scoped keys will be bound to it.
	AdminOrganizationHeader = "X-Organization-ID"

	// GUISuperAdminKey is the Gin context key holding whether the signed-in admin is a
	// super-admin (bool). Set by GUIAuthMiddleware from AdminAccount.IsSuperAdmin.
	GUISuperAdminKey = "admin_is_super"

	// GUIOrgRoleKey holds the signed-in admin's role in the active GUI organization
	// ("owner", "admin", or "super" for super-admins). Set by GUIOrgMiddleware.
	GUIOrgRoleKey = "admin_org_role"

	// AdminSuperAdminKey is the Gin context key holding whether an admin API request is
	// authenticated with a global/super-admin key (static env key or a DB admin key without
	// an organization_id). Org-bound admin keys set it to false.
	AdminSuperAdminKey = "admin_api_is_super"

	// ApiKeyOrganizationIDKey holds the organization id (uuid.UUID) of an org-bound admin
	// API key, or uuid.Nil. Set by AdminAuthMiddleware; AdminOrgMiddleware turns it into the
	// active organization and rejects a conflicting X-Organization-ID header.
	ApiKeyOrganizationIDKey = "api_key_organization_id" // #nosec G101 -- context key string, not a credential

	// ActiveOrganizationIDKey is the Gin context key holding the active organization id
	// (uuid.UUID). Set by GUIOrgMiddleware for every GUI request and by AdminOrgMiddleware
	// when X-Organization-ID is supplied.
	ActiveOrganizationIDKey = "active_organization_id"

	// ActiveOrganizationNameKey holds the active organization name (string).
	ActiveOrganizationNameKey = "active_organization_name"

	// SCIM token authentication context (set by SCIMAuthMiddleware).
	SCIMOrganizationIDKey = "scim_organization_id"
	SCIMTokenIDKey        = "scim_token_id"    // #nosec G101 -- context key string, not a credential
	SCIMTokenLabelKey     = "scim_token_label" // #nosec G101 -- context key string, not a credential

	// ThemeCookieName is the name of the cookie that stores the admin GUI theme preference.
	ThemeCookieName = "gui_theme"

	// GUIAdminIDKey is the Gin context key for the authenticated admin's ID.
	GUIAdminIDKey = "admin_id"

	// GUIAdminUsernameKey is the Gin context key for the authenticated admin's username.
	GUIAdminUsernameKey = "admin_username"

	// GUISessionIDKey is the Gin context key for the current session ID.
	GUISessionIDKey = "admin_session_id"

	// CSRFTokenKey is the Gin context key where the CSRF token is stored for templates.
	CSRFTokenKey = "csrf_token"

	// RateLimitErrorKey is the Gin context key set by the rate limiter
	// when a request is rate-limited. The value is the error message string.
	RateLimitErrorKey = "rate_limit_error"

	// AdminStepUpFailureKey marks a request rejected by step-up enforcement so the generic
	// admin mutation audit does not record the failed mutation a second time. The step-up
	// middleware/flow writes its own dedicated audit entry.
	AdminStepUpFailureKey = "admin_step_up_failure"

	// AuthTypeKey is the Gin context key set by API key middleware to indicate
	// how the request was authenticated. Handlers can use this to adjust behavior
	// based on access type (e.g., hide sensitive fields for app-level access).
	AuthTypeKey = "auth_type"

	// AuthTypeAdmin indicates the request was authenticated with an admin API key.
	AuthTypeAdmin = "admin"

	// AuthTypeApp indicates the request was authenticated with a per-application API key.
	AuthTypeApp = "app"

	// ApiKeyScopesKey is the Gin context key for the scopes granted by the validated API key.
	// Value is []string; set by AppApiKeyMiddleware and AdminAuthMiddleware after successful validation.
	ApiKeyScopesKey = "api_key_scopes" // #nosec G101 -- context key string, not a credential
)

// SessionValidator is the interface used by GUI middleware to validate sessions
// and manage CSRF tokens. Implemented by admin.AccountService.
type SessionValidator interface {
	// ValidateSession checks if a session ID is valid and returns the associated admin account.
	ValidateSession(sessionID string) (*models.AdminAccount, error)

	// GenerateCSRFToken creates a CSRF token bound to the session.
	GenerateCSRFToken(sessionID string) (string, error)

	// ValidateCSRFToken checks if the provided token matches the stored one for the session.
	ValidateCSRFToken(sessionID, token string) bool
}

// SetSessionCookie sets the admin session cookie with security flags.
// Uses http.SetCookie directly to set SameSite=Strict (not supported by Gin's c.SetCookie).
func SetSessionCookie(c *gin.Context, sessionID string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{ // #nosec G124 -- Secure is set dynamically via IsSecureCookie(c); HttpOnly and SameSite=Strict are always set
		Name:     AdminSessionCookie,
		Value:    sessionID,
		Path:     "/gui",
		MaxAge:   maxAge,
		Secure:   IsSecureCookie(c),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearSessionCookie removes the admin session cookie.
func ClearSessionCookie(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{ // #nosec G124 -- Secure is set dynamically via IsSecureCookie(c); HttpOnly and SameSite=Strict are always set
		Name:     AdminSessionCookie,
		Value:    "",
		Path:     "/gui",
		MaxAge:   -1,
		Secure:   IsSecureCookie(c),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

// IsSecureCookie returns true if the request is over HTTPS (Secure flag for cookies).
func IsSecureCookie(c *gin.Context) bool {
	return c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
}

// ClearRateLimitFallback is a hook set by the rate-limit middleware package.
// It clears the in-memory fallback counters for a given prefix + identifier.
// Callers (e.g. login handlers) should invoke this alongside the Redis clear
// so that both stores are reset on success.
//
// The function is nil until the middleware package's init() registers it.
var ClearRateLimitFallback func(keyPrefix, identifier string)

// GetTheme reads the gui_theme cookie and returns "dark" or "light" (default).
// Used by GUI handlers to populate TemplateData.Theme for server-side theme injection.
func GetTheme(c *gin.Context) string {
	theme, err := c.Cookie(ThemeCookieName)
	if err != nil || theme != "dark" {
		return "light"
	}
	return "dark"
}

// ApiKeyValidator is the interface used by admin/app API key middleware to validate keys
// against hashed keys stored in the database. Implemented by admin.Repository.
type ApiKeyValidator interface {
	// FindActiveKeyByHash looks up an active (non-revoked, non-expired) API key by its SHA-256 hash.
	// Returns nil, nil if no matching key is found.
	FindActiveKeyByHash(keyHash string) (*models.ApiKey, error)

	// UpdateApiKeyLastUsed sets the last_used_at timestamp to now (fire-and-forget).
	UpdateApiKeyLastUsed(id uuid.UUID)

	// IncrementDailyUsage increments the daily usage counter for the key (fire-and-forget).
	IncrementDailyUsage(id uuid.UUID)
}
