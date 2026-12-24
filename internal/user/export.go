package user

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/log"
	"github.com/gjovanovicst/auth_api/internal/util"
	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

// buildProfileExport assembles the export document from the rows the handler loaded for
// the caller. It is separated from the handler so the "no secret material" guarantee can
// be asserted with a fully populated user (hash, 2FA secret, recovery codes, social
// tokens, passkey credential, password history).
func buildProfileExport(
	user *models.User,
	roles []dto.ProfileExportRole,
	passkeys []dto.ProfileExportPasskey,
	trustedDevices int64,
	sessions []dto.ProfileExportSession,
	now time.Time,
) dto.ProfileExportResponse {
	if roles == nil {
		roles = []dto.ProfileExportRole{}
	}
	if passkeys == nil {
		passkeys = []dto.ProfileExportPasskey{}
	}
	if sessions == nil {
		sessions = []dto.ProfileExportSession{}
	}

	social := make([]dto.ProfileExportSocialAccount, 0, len(user.SocialAccounts))
	for _, account := range user.SocialAccounts {
		social = append(social, dto.ProfileExportSocialAccount{
			Provider: account.Provider,
			Email:    account.Email,
			Name:     account.Name,
			LinkedAt: account.CreatedAt,
		})
	}

	return dto.ProfileExportResponse{
		ExportedAt: now,
		Profile: dto.ProfileExportProfile{
			ID:                  user.ID,
			AppID:               user.AppID,
			Email:               user.Email,
			EmailVerified:       user.EmailVerified,
			Name:                user.Name,
			FirstName:           user.FirstName,
			LastName:            user.LastName,
			ProfilePicture:      user.ProfilePicture,
			Locale:              user.Locale,
			IsActive:            user.IsActive,
			PhoneNumber:         user.PhoneNumber,
			PhoneVerified:       user.PhoneVerified,
			BackupEmail:         user.BackupEmail,
			BackupEmailVerified: user.BackupEmailVerified,
			PasswordChangedAt:   user.PasswordChangedAt,
			CreatedAt:           user.CreatedAt,
			UpdatedAt:           user.UpdatedAt,
		},
		TwoFA: dto.ProfileExportTwoFA{
			Enabled:             user.TwoFAEnabled,
			Method:              user.TwoFAMethod,
			BackupEmailSet:      user.BackupEmail != "",
			BackupEmailVerified: user.BackupEmailVerified,
			TrustedDeviceCount:  trustedDevices,
		},
		SocialAccounts: social,
		Passkeys:       passkeys,
		Roles:          roles,
		Sessions:       sessions,
	}
}

// ExportProfile handles GET /profile/export.
// @Summary Export the authenticated user's data
// @Description Returns the caller's own data as a JSON attachment: profile, 2FA status, linked social accounts, passkey metadata, role assignments and active-session metadata. Secrets (password hashes, TOTP secrets, recovery codes, tokens, passkey credential material) are never included.
// @Tags authentication
// @Produce json
// @Security BearerAuth
// @Success 200 {object} dto.ProfileExportResponse
// @Failure 401 {object} dto.ErrorResponse
// @Failure 403 {object} dto.ErrorResponse
// @Failure 404 {object} dto.ErrorResponse
// @Failure 500 {object} dto.ErrorResponse
// @Router /profile/export [get]
func (h *Handler) ExportProfile(c *gin.Context) {
	userIDVal, exists := c.Get("userID")
	if !exists {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "User ID not found in context"})
		return
	}
	userID, ok := userIDVal.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Invalid user ID in context"})
		return
	}

	user, err := h.Service.Repo.GetUserByID(userID)
	if err != nil {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "User not found"})
		return
	}

	appID := user.AppID
	if raw, ok := c.Get("app_id"); ok {
		if id, ok := raw.(uuid.UUID); ok {
			appID = id
		}
	}

	roles := h.exportRoles(user.ID)
	passkeys := h.exportPasskeys(user.ID)
	trustedDevices := h.exportTrustedDeviceCount(user.ID, appID)
	sessions := h.exportSessions(appID, user.ID)

	export := buildProfileExport(user, roles, passkeys, trustedDevices, sessions, time.Now().UTC())

	ipAddress, userAgent := util.GetClientInfo(c)
	if service := log.GetLogService(); service != nil {
		service.LogActivity(appID, user.ID, log.EventDataExport, ipAddress, userAgent, map[string]interface{}{
			"sections":      []string{"profile", "two_fa", "social_accounts", "passkeys", "roles", "sessions"},
			"session_count": len(sessions),
		})
	}

	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"profile-export-%s.json\"", user.ID.String()))
	c.JSON(http.StatusOK, export)
}

// exportRoles returns the caller's role assignments, joined with role and application
// names. A query failure is non-fatal: the section is returned empty rather than failing
// the export.
func (h *Handler) exportRoles(userID uuid.UUID) []dto.ProfileExportRole {
	roles := []dto.ProfileExportRole{}
	if h.Service.DB == nil {
		return roles
	}

	type roleRow struct {
		AppID      uuid.UUID
		AppName    string
		Role       string
		AssignedAt time.Time
	}
	var rows []roleRow
	err := h.Service.DB.Table("user_roles AS ur").
		Select("ur.app_id, COALESCE(a.name, '') AS app_name, r.name AS role, ur.assigned_at").
		Joins("JOIN roles r ON r.id = ur.role_id").
		Joins("LEFT JOIN applications a ON a.id = ur.app_id").
		Where("ur.user_id = ?", userID).
		Order("ur.app_id, r.name").
		Scan(&rows).Error
	if err != nil {
		return roles
	}

	for _, row := range rows {
		roles = append(roles, dto.ProfileExportRole{
			AppID:      row.AppID,
			AppName:    row.AppName,
			Role:       row.Role,
			AssignedAt: row.AssignedAt,
		})
	}
	return roles
}

// exportPasskeys returns passkey metadata for the caller. Credential ids and public keys
// stay in the database.
func (h *Handler) exportPasskeys(userID uuid.UUID) []dto.ProfileExportPasskey {
	passkeys := []dto.ProfileExportPasskey{}
	if h.Service.DB == nil {
		return passkeys
	}

	var credentials []models.WebAuthnCredential
	if err := h.Service.DB.Where("user_id = ?", userID).Order("created_at ASC").Find(&credentials).Error; err != nil {
		return passkeys
	}

	for _, credential := range credentials {
		passkeys = append(passkeys, dto.ProfileExportPasskey{
			Name:       credential.Name,
			Transports: credential.Transports,
			CreatedAt:  credential.CreatedAt,
			LastUsedAt: credential.LastUsedAt,
		})
	}
	return passkeys
}

func (h *Handler) exportTrustedDeviceCount(userID, appID uuid.UUID) int64 {
	if h.Service.DB == nil {
		return 0
	}
	var count int64
	if err := h.Service.DB.Model(&models.TrustedDevice{}).
		Where("user_id = ? AND app_id = ? AND expires_at > ?", userID, appID, time.Now().UTC()).
		Count(&count).Error; err != nil {
		return 0
	}
	return count
}

func (h *Handler) exportSessions(appID, userID uuid.UUID) []dto.ProfileExportSession {
	sessions := []dto.ProfileExportSession{}
	if h.Service.SessionService == nil {
		return sessions
	}

	result, appErr := h.Service.SessionService.ListSessions(appID.String(), userID.String(), "")
	if appErr != nil || result == nil {
		return sessions
	}

	for _, session := range result.Sessions {
		sessions = append(sessions, dto.ProfileExportSession{
			IPAddress:  session.IPAddress,
			UserAgent:  session.UserAgent,
			CreatedAt:  session.CreatedAt,
			LastActive: session.LastActive,
		})
	}
	return sessions
}
