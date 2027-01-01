package admin

import (
	"errors"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ListAdminExternalIdentities returns all organisation IdP links owned by an admin.
func (r *Repository) ListAdminExternalIdentities(adminID uuid.UUID) ([]models.AdminExternalIdentity, error) {
	var links []models.AdminExternalIdentity
	err := r.DB.Where("admin_id = ?", adminID).Order("created_at asc").Find(&links).Error
	return links, err
}

// GetAdminExternalIdentity returns one link owned by an admin.
func (r *Repository) GetAdminExternalIdentity(adminID, linkID uuid.UUID) (*models.AdminExternalIdentity, error) {
	var link models.AdminExternalIdentity
	err := r.DB.Where("admin_id = ? AND id = ?", adminID, linkID).First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &link, nil
}

// GetAdminExternalIdentityByProviderSubject resolves a link by the immutable IdP subject.
func (r *Repository) GetAdminExternalIdentityByProviderSubject(
	providerID uuid.UUID,
	subject string,
) (*models.AdminExternalIdentity, error) {
	var link models.AdminExternalIdentity
	err := r.DB.Where("provider_id = ? AND subject = ?", providerID, subject).First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &link, nil
}

// CreateAdminExternalIdentity creates an explicit admin-to-provider link. Unique
// constraints on (provider_id, subject) and (provider_id, admin_id) are enforced by the
// database and reported to the caller.
func (r *Repository) CreateAdminExternalIdentity(link *models.AdminExternalIdentity) error {
	return r.DB.Create(link).Error
}

// DeleteAdminExternalIdentity removes one link owned by an admin.
func (r *Repository) DeleteAdminExternalIdentity(adminID, linkID uuid.UUID) (bool, error) {
	result := r.DB.Where("admin_id = ? AND id = ?", adminID, linkID).Delete(&models.AdminExternalIdentity{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// SetAdminExternalIdentityEnabled toggles one link owned by an admin.
func (r *Repository) SetAdminExternalIdentityEnabled(adminID, linkID uuid.UUID, enabled bool) (bool, error) {
	result := r.DB.Model(&models.AdminExternalIdentity{}).
		Where("admin_id = ? AND id = ?", adminID, linkID).
		Update("enabled", enabled)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// RecordAdminExternalIdentityLogin updates the non-authoritative email/last-login display
// fields on a link. The immutable subject is never changed.
func (r *Repository) RecordAdminExternalIdentityLogin(linkID uuid.UUID, email string, at time.Time) error {
	updates := map[string]interface{}{"last_login_at": at}
	if email != "" {
		updates["email"] = email
	}
	return r.DB.Model(&models.AdminExternalIdentity{}).Where("id = ?", linkID).Updates(updates).Error
}
