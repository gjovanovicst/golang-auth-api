package admin

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/audit"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

const (
	adminStepUpTTL        = 10 * time.Minute
	adminStepUpPendingTTL = 10 * time.Minute
)

type adminStepUpPending struct {
	AdminID   string `json:"admin_id"`
	SessionID string `json:"session_id"`
	ReturnTo  string `json:"return_to"`
	Method    string `json:"method"`
}

func newAdminStepUpToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (h *GUIHandler) loadAdminStepUpPending(c *gin.Context, token string) (*adminStepUpPending, error) {
	if token == "" {
		return nil, nil
	}
	encoded, err := redis.GetAdminStepUpPending(token)
	if err != nil || encoded == "" {
		return nil, err
	}
	var pending adminStepUpPending
	if err := json.Unmarshal([]byte(encoded), &pending); err != nil {
		return nil, nil
	}
	if pending.AdminID == "" || pending.AdminID != c.GetString(web.GUIAdminIDKey) ||
		pending.SessionID == "" || pending.SessionID != c.GetString(web.GUISessionIDKey) {
		return nil, nil
	}
	return &pending, nil
}

func (h *GUIHandler) renderAdminStepUp(c *gin.Context, status int, returnTo, errorMessage string) {
	account, err := h.AccountService.Repo.GetByID(c.GetString(web.GUIAdminIDKey))
	if err != nil {
		c.Redirect(http.StatusFound, "/gui/login")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.HTML(status, "step_up", gin.H{
		"Theme":         web.GetTheme(c),
		"Error":         errorMessage,
		"Return":        safeAdminRedirect(returnTo),
		"AdminUsername": account.Username,
		"TwoFAEnabled":  account.TwoFAEnabled,
		"TwoFAMethod":   account.TwoFAMethod,
		"CSRFToken":     getCSRFToken(c),
	})
}

func (h *GUIHandler) renderAdminStepUp2FA(c *gin.Context, status int, pending *adminStepUpPending, token, errorMessage string) {
	c.Header("Cache-Control", "no-store")
	c.HTML(status, "step_up_2fa", gin.H{
		"Theme":       web.GetTheme(c),
		"Error":       errorMessage,
		"TempToken":   token,
		"TwoFAMethod": pending.Method,
		"Return":      safeAdminRedirect(pending.ReturnTo),
		"CSRFToken":   getCSRFToken(c),
	})
}

func clearAdminStepUpRateLimits(c *gin.Context) {
	_ = redis.ClearLoginAttempts(c.ClientIP())
	_ = redis.ClearRateLimitKeys("gui:login", c.ClientIP())
	if web.ClearRateLimitFallback != nil {
		web.ClearRateLimitFallback("gui:login", c.ClientIP())
	}
}

func stepUpSessionExpiredURL(returnTo string) string {
	return "/gui/step-up?return=" + url.QueryEscape(safeAdminRedirect(returnTo)) + "&error=session_expired"
}

// AdminStepUpPage renders the local re-authentication form for the current admin session.
// GET /gui/step-up
func (h *GUIHandler) AdminStepUpPage(c *gin.Context) {
	returnTo := safeAdminRedirect(c.Query("return"))
	errorMessage := ""
	switch c.Query("error") {
	case "session_expired":
		errorMessage = "Your re-authentication session expired. Please start again."
	case "rate_limited":
		errorMessage = "Too many attempts. Please wait before trying again."
	}
	h.renderAdminStepUp(c, http.StatusOK, returnTo, errorMessage)
}

// AdminStepUpStart verifies the current admin's local password. For 2FA-enabled admins it
// creates a browser-bound pending transaction and redirects to the second-factor page;
// otherwise it issues the short-lived step-up marker for the current session.
// POST /gui/step-up
func (h *GUIHandler) AdminStepUpStart(c *gin.Context) {
	returnTo := safeAdminRedirect(c.PostForm("return"))
	if _, exists := c.Get(web.RateLimitErrorKey); exists {
		h.renderAdminStepUp(c, http.StatusTooManyRequests, returnTo, "Too many attempts. Please wait before trying again.")
		return
	}
	password := c.PostForm("password")
	if strings.TrimSpace(password) == "" {
		h.renderAdminStepUp(c, http.StatusBadRequest, returnTo, "Password is required.")
		return
	}
	adminID := c.GetString(web.GUIAdminIDKey)
	sessionID := c.GetString(web.GUISessionIDKey)
	account, err := h.AccountService.VerifyPassword(adminID, password)
	if err != nil {
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up", map[string]interface{}{
			"stage": "password",
		})
		h.renderAdminStepUp(c, http.StatusUnauthorized, returnTo, "Re-authentication failed. Please try again.")
		return
	}
	if account.TwoFAEnabled {
		token, err := newAdminStepUpToken()
		if err != nil {
			audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up", map[string]interface{}{"stage": "two_fa_start"})
			h.renderAdminStepUp(c, http.StatusInternalServerError, returnTo, "Re-authentication is temporarily unavailable. Please try again.")
			return
		}
		payload, err := json.Marshal(adminStepUpPending{
			AdminID: adminID, SessionID: sessionID, ReturnTo: returnTo, Method: account.TwoFAMethod,
		})
		if err != nil || redis.SetAdminStepUpPending(token, string(payload), adminStepUpPendingTTL) != nil {
			audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up", map[string]interface{}{"stage": "two_fa_start"})
			h.renderAdminStepUp(c, http.StatusServiceUnavailable, returnTo, "Re-authentication is temporarily unavailable. Please try again.")
			return
		}
		if account.TwoFAMethod == "email" {
			if err := h.AccountService.GenerateAndSendEmail2FACode(adminID); err != nil {
				_ = redis.DeleteAdminStepUpPending(token)
				audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up", map[string]interface{}{"stage": "two_fa_email"})
				h.renderAdminStepUp(c, http.StatusServiceUnavailable, returnTo, "Re-authentication is temporarily unavailable. Please try again.")
				return
			}
		}
		c.Redirect(http.StatusFound, "/gui/step-up/2fa?token="+url.QueryEscape(token))
		return
	}
	if err := redis.SetAdminStepUp(sessionID, adminID, adminStepUpTTL); err != nil {
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up", map[string]interface{}{"stage": "marker"})
		h.renderAdminStepUp(c, http.StatusServiceUnavailable, returnTo, "Re-authentication is temporarily unavailable. Please try again.")
		return
	}
	clearAdminStepUpRateLimits(c)
	audit.AdminAction(c, "admin_step_up.success", uuid.Nil, "/gui/step-up", map[string]interface{}{
		"method": "password",
		"two_fa": false,
	})
	c.Redirect(http.StatusFound, returnTo)
}

// AdminStepUp2FAPage renders the second-factor step-up page for a valid pending token tied
// to the current admin session.
// GET /gui/step-up/2fa
func (h *GUIHandler) AdminStepUp2FAPage(c *gin.Context) {
	token := c.Query("token")
	pending, err := h.loadAdminStepUpPending(c, token)
	if err != nil {
		h.renderAdminStepUp(c, http.StatusServiceUnavailable, "/gui/", "Re-authentication is temporarily unavailable. Please try again.")
		return
	}
	if pending == nil {
		c.Redirect(http.StatusFound, "/gui/step-up?error=session_expired")
		return
	}
	h.renderAdminStepUp2FA(c, http.StatusOK, pending, token, "")
}

// AdminStepUp2FASubmit verifies the enabled second factor and issues the session-bound
// step-up marker.
// POST /gui/step-up/2fa
func (h *GUIHandler) AdminStepUp2FASubmit(c *gin.Context) {
	token := c.PostForm("temp_token")
	pending, err := h.loadAdminStepUpPending(c, token)
	if err != nil {
		h.renderAdminStepUp(c, http.StatusServiceUnavailable, "/gui/", "Re-authentication is temporarily unavailable. Please try again.")
		return
	}
	if pending == nil {
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up/2fa", map[string]interface{}{"stage": "two_fa_session"})
		c.Redirect(http.StatusFound, stepUpSessionExpiredURL("/gui/"))
		return
	}
	if _, exists := c.Get(web.RateLimitErrorKey); exists {
		_ = redis.DeleteAdminStepUpPending(token)
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up/2fa", map[string]interface{}{"stage": "two_fa_rate_limit"})
		c.Redirect(http.StatusFound, stepUpSessionExpiredURL(pending.ReturnTo))
		return
	}
	code := strings.TrimSpace(c.PostForm("code"))
	if code == "" {
		h.renderAdminStepUp2FA(c, http.StatusBadRequest, pending, token, "Verification code is required.")
		return
	}
	account, err := h.AccountService.Repo.GetByID(pending.AdminID)
	if err != nil {
		_ = redis.DeleteAdminStepUpPending(token)
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up/2fa", map[string]interface{}{"stage": "two_fa_admin"})
		c.Redirect(http.StatusFound, stepUpSessionExpiredURL(pending.ReturnTo))
		return
	}
	method := account.TwoFAMethod
	if method == "" {
		method = pending.Method
	}
	useRecovery := c.PostForm("use_recovery") == "true"
	if useRecovery {
		err = h.AccountService.VerifyRecoveryCode(pending.AdminID, code)
	} else if method == "email" {
		err = h.AccountService.VerifyEmail2FACode(pending.AdminID, code)
	} else {
		err = h.AccountService.VerifyTOTPCode(pending.AdminID, code)
	}
	if err != nil {
		failures, _ := h.AccountService.Record2FAFailure(pending.AdminID)
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up/2fa", map[string]interface{}{
			"stage":         "two_fa",
			"two_fa_method": method,
		})
		if failures >= MaxAdmin2FAAttempts {
			_ = redis.DeleteAdminStepUpPending(token)
			c.Redirect(http.StatusFound, stepUpSessionExpiredURL(pending.ReturnTo))
			return
		}
		h.renderAdminStepUp2FA(c, http.StatusUnauthorized, pending, token, "Invalid verification code. Please try again.")
		return
	}
	h.AccountService.Clear2FAFailures(pending.AdminID)
	_ = redis.DeleteAdminStepUpPending(token)
	if err := redis.SetAdminStepUp(pending.SessionID, pending.AdminID, adminStepUpTTL); err != nil {
		audit.AdminAction(c, "admin_step_up.failed", uuid.Nil, "/gui/step-up/2fa", map[string]interface{}{"stage": "marker"})
		h.renderAdminStepUp(c, http.StatusServiceUnavailable, pending.ReturnTo, "Re-authentication is temporarily unavailable. Please try again.")
		return
	}
	clearAdminStepUpRateLimits(c)
	audit.AdminAction(c, "admin_step_up.success", uuid.Nil, "/gui/step-up/2fa", map[string]interface{}{
		"method":        "password+2fa",
		"two_fa":        true,
		"two_fa_method": method,
	})
	c.Redirect(http.StatusFound, safeAdminRedirect(pending.ReturnTo))
}
