package user

import (
	"fmt"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository struct {
	DB *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{DB: db}
}

// CreateUser creates an organisation user identity, its direct membership in the
// application, and stores the organisation derived from app -> tenant.
func (r *Repository) CreateUser(user *models.User, appID uuid.UUID) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		var organizationIDStr string
		if err := tx.Raw(`SELECT t.organization_id
			FROM applications a JOIN tenants t ON t.id = a.tenant_id
			WHERE a.id = ?`, appID).Scan(&organizationIDStr).Error; err != nil {
			return err
		}
		organizationID, parseErr := uuid.Parse(organizationIDStr)
		if parseErr != nil || organizationID == uuid.Nil {
			return fmt.Errorf("application %s has no organization", appID)
		}
		user.OrganizationID = organizationID
		if err := tx.Create(user).Error; err != nil {
			return err
		}
		return tx.Create(&models.UserAppMembership{
			UserID: user.ID,
			AppID:  appID,
			Source: "registration",
		}).Error
	})
}

// GetOrganizationIDForApp resolves the organisation via app -> tenant.
func (r *Repository) GetOrganizationIDForApp(appID string) (uuid.UUID, error) {
	var organizationIDStr string
	if err := r.DB.Raw(`SELECT t.organization_id
		FROM applications a JOIN tenants t ON t.id = a.tenant_id
		WHERE a.id = ?`, appID).Scan(&organizationIDStr).Error; err != nil {
		return uuid.Nil, err
	}
	if organizationIDStr == "" {
		return uuid.Nil, gorm.ErrRecordNotFound
	}
	return uuid.Parse(organizationIDStr)
}

// GetOrganizationUserByEmail resolves the organisation identity by normalised email
// within the application's organisation, without requiring app membership.
func (r *Repository) GetOrganizationUserByEmail(appID, email string) (*models.User, error) {
	organizationID, err := r.GetOrganizationIDForApp(appID)
	if err != nil {
		return nil, err
	}
	var user models.User
	err = r.DB.Where("organization_id = ? AND lower(email) = lower(?)", organizationID, email).
		First(&user).Error
	return &user, err
}

// GetUserByEmail resolves the organisation identity in the application's organisation and
// requires effective access (direct membership or team role grant).
func (r *Repository) GetUserByEmail(appID, email string) (*models.User, error) {
	user, err := r.GetOrganizationUserByEmail(appID, email)
	if err != nil {
		return user, err
	}
	hasAccess, err := r.UserHasAppAccess(user.ID.String(), appID)
	if err != nil {
		return user, err
	}
	if !hasAccess {
		return user, gorm.ErrRecordNotFound
	}
	return user, nil
}

// UserHasAppAccess reports whether a user has direct membership or team-derived access to
// an application.
func (r *Repository) UserHasAppAccess(userID, appID string) (bool, error) {
	var direct int64
	if err := r.DB.Model(&models.UserAppMembership{}).
		Where("user_id = ? AND app_id = ?", userID, appID).
		Count(&direct).Error; err != nil {
		return false, err
	}
	if direct > 0 {
		return true, nil
	}
	var team int64
	err := r.DB.Table("team_members").
		Joins("JOIN team_roles ON team_roles.team_id = team_members.team_id").
		Joins("JOIN roles ON roles.id = team_roles.role_id AND roles.app_id = team_roles.app_id").
		Where("team_members.user_id = ? AND team_roles.app_id = ?", userID, appID).
		Count(&team).Error
	return team > 0, err
}

// CheckUserAppAccess verifies that the application belongs to the organisation, the user
// is active in that organisation and still has effective access to the application.
func (r *Repository) CheckUserAppAccess(userID, appID, organizationID string) (bool, error) {
	var appCount int64
	if err := r.DB.Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", appID, organizationID).
		Count(&appCount).Error; err != nil {
		return false, err
	}
	if appCount == 0 {
		return false, nil
	}
	var userCount int64
	if err := r.DB.Model(&models.User{}).
		Where("id = ? AND organization_id = ? AND is_active = ?", userID, organizationID, true).
		Count(&userCount).Error; err != nil {
		return false, err
	}
	if userCount == 0 {
		return false, nil
	}
	return r.UserHasAppAccess(userID, appID)
}

// EnsureAppMembership adds a direct application membership if it does not already exist.
func (r *Repository) EnsureAppMembership(userID, appID, source string) error {
	return r.DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.UserAppMembership{
		UserID: uuid.MustParse(userID),
		AppID:  uuid.MustParse(appID),
		Source: source,
	}).Error
}

// GetAppIDsForUser returns all applications the user can access directly or through team
// role grants.
func (r *Repository) GetAppIDsForUser(userID string) ([]string, error) {
	var uuids []uuid.UUID
	err := r.DB.Raw(`SELECT DISTINCT app_id FROM (
		SELECT app_id FROM user_app_memberships WHERE user_id = ?
		UNION
		SELECT tr.app_id FROM team_members tm
		JOIN team_roles tr ON tr.team_id = tm.team_id
		WHERE tm.user_id = ?
	) access`, userID, userID).Scan(&uuids).Error
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(uuids))
	for _, id := range uuids {
		ids = append(ids, id.String())
	}
	return ids, nil
}

func (r *Repository) GetUserByID(id string) (*models.User, error) {
	var user models.User
	err := r.DB.Preload("SocialAccounts").Where("id = ?", id).First(&user).Error
	return &user, err
}

func (r *Repository) UpdateUser(user *models.User) error {
	return r.DB.Save(user).Error
}

func (r *Repository) UpdateUserPassword(userID, hashedPassword string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Update("password_hash", hashedPassword).Error
}

// UpdateUserPasswordWithHistory sets password_hash, password_history, and password_changed_at atomically.
func (r *Repository) UpdateUserPasswordWithHistory(userID, hashedPassword string, history []byte) error {
	now := time.Now()
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"password_hash":       hashedPassword,
		"password_history":    history,
		"password_changed_at": &now,
	}).Error
}

func (r *Repository) UpdateUserEmailVerified(userID string, verified bool) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Update("email_verified", verified).Error
}

// 2FA related methods

// Enable2FA enables 2FA for a user and stores the secret and recovery codes.
// Defaults to TOTP method for backward compatibility.
func (r *Repository) Enable2FA(userID, secret, recoveryCodes string) error {
	return r.Enable2FAWithMethod(userID, secret, recoveryCodes, "totp")
}

// Enable2FAWithMethod enables 2FA for a user with a specific method ("totp" or "email").
func (r *Repository) Enable2FAWithMethod(userID, secret, recoveryCodes, method string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"two_fa_enabled":        true,
		"two_fa_secret":         secret,
		"two_fa_recovery_codes": recoveryCodes,
		"two_fa_method":         method,
	}).Error
}

// Disable2FA disables 2FA for a user
func (r *Repository) Disable2FA(userID string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"two_fa_enabled":        false,
		"two_fa_secret":         "",
		"two_fa_recovery_codes": nil,
		"two_fa_method":         "",
	}).Error
}

// UpdateRecoveryCodes updates the recovery codes for a user
func (r *Repository) UpdateRecoveryCodes(userID, recoveryCodes string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Update("two_fa_recovery_codes", recoveryCodes).Error
}

// DeleteUser deletes a user and all related data within a transaction.
// FK-constrained tables (social_accounts, user_roles) are deleted first to avoid
// "update or delete violates foreign key constraint" errors from NO ACTION constraints.
func (r *Repository) DeleteUser(userID string) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		// 1. social_accounts.user_id → users.id (NOT NULL, NO ACTION) — must delete first
		if err := tx.Exec("DELETE FROM social_accounts WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		// 2. user_roles.user_id → users.id (NOT NULL, NO ACTION) — must delete first
		if err := tx.Exec("DELETE FROM user_roles WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		// 3. trusted_devices — no FK constraint, but clean up
		if err := tx.Exec("DELETE FROM trusted_devices WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		// 4. web_authn_credentials — no FK constraint, but clean up
		if err := tx.Exec("DELETE FROM web_authn_credentials WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		// 5. activity_logs — no FK constraint, but clean up
		if err := tx.Exec("DELETE FROM activity_logs WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		// 6. team memberships and org-identity membership rows (v2.0)
		if err := tx.Exec("DELETE FROM team_members WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM user_app_memberships WHERE user_id = ?", userID).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM user_aliases WHERE old_user_id = ? OR canonical_user_id = ?", userID, userID).Error; err != nil {
			return err
		}
		// 7. Finally hard-delete the user row
		return tx.Where("id = ?", userID).Delete(&models.User{}).Error
	})
}

// UpdateUserProfile updates user profile fields (name, first_name, last_name, profile_picture, locale)
func (r *Repository) UpdateUserProfile(userID string, updates map[string]interface{}) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(updates).Error
}

// UpdateUserEmail updates user email and sets email_verified to false
func (r *Repository) UpdateUserEmail(userID, newEmail string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"email":          newEmail,
		"email_verified": false,
	}).Error
}

// ClearLockout clears the lockout fields for a user (auto-unlock on expired lockout).
func (r *Repository) ClearLockout(userID string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"locked_at":       nil,
		"lock_reason":     "",
		"lock_expires_at": nil,
	}).Error
}

// SetBackupEmail sets the pending backup email for a user (not yet verified).
func (r *Repository) SetBackupEmail(userID, backupEmail string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"backup_email":          backupEmail,
		"backup_email_verified": false,
	}).Error
}

// VerifyBackupEmail marks the backup email as verified.
func (r *Repository) VerifyBackupEmail(userID string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Update("backup_email_verified", true).Error
}

// ClearBackupEmail removes the backup email and its verified status.
func (r *Repository) ClearBackupEmail(userID string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"backup_email":          "",
		"backup_email_verified": false,
	}).Error
}

// SaveAndSwitchToBackupEmail2FA atomically saves the user's current 2FA method/secret as
// "previous" fields and switches the active method to backup_email.
// This allows DisableBackupEmail2FAMethod to fully restore the prior configuration.
func (r *Repository) SaveAndSwitchToBackupEmail2FA(userID, previousMethod, previousSecret, recoveryCodes string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"two_fa_previous_method": previousMethod,
		"two_fa_previous_secret": previousSecret,
		"two_fa_enabled":         true,
		"two_fa_method":          "backup_email",
		"two_fa_secret":          "",
		"two_fa_recovery_codes":  recoveryCodes,
	}).Error
}

// RestorePreviousTwoFAMethod reverts a user from backup_email 2FA back to their prior method.
// It reads the previously saved method/secret, restores them, and clears the "previous" fields.
// If no prior method was saved the user ends up with 2FA disabled.
func (r *Repository) RestorePreviousTwoFAMethod(userID string) error {
	var user models.User
	if err := r.DB.Select("two_fa_previous_method, two_fa_previous_secret").
		Where("id = ?", userID).First(&user).Error; err != nil {
		return err
	}

	enabled := user.TwoFAPreviousMethod != ""
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"two_fa_method":          user.TwoFAPreviousMethod,
		"two_fa_secret":          user.TwoFAPreviousSecret,
		"two_fa_enabled":         enabled,
		"two_fa_previous_method": "",
		"two_fa_previous_secret": "",
		// Keep recovery codes — they remain valid for the restored method.
	}).Error
}

// SetPhoneNumber sets the phone number for a user (not yet verified).
func (r *Repository) SetPhoneNumber(userID, phone string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"phone_number":   phone,
		"phone_verified": false,
	}).Error
}

// VerifyPhoneNumber marks the phone number as verified.
func (r *Repository) VerifyPhoneNumber(userID string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Update("phone_verified", true).Error
}

// ClearPhone removes the phone number and its verified status.
func (r *Repository) ClearPhone(userID string) error {
	return r.DB.Model(&models.User{}).Where("id = ?", userID).Updates(map[string]interface{}{
		"phone_number":   "",
		"phone_verified": false,
	}).Error
}
