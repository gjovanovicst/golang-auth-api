package provisioning

import (
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"gorm.io/gorm"
)

// ReencryptResult counts target credentials by outcome.
type ReencryptResult struct {
	Migrated       int
	AlreadyCurrent int
}

// ReencryptCredentials moves every target credential to the current encryption key. Each new
// ciphertext is decrypted and compared before it is written; a dry run writes nothing.
func ReencryptCredentials(db *gorm.DB, cipher *webhook.Cipher, dryRun bool) (ReencryptResult, error) {
	var result ReencryptResult
	if !cipher.Enabled() {
		return result, webhook.ErrEncryptionKeyMissing
	}
	var targets []models.SCIMTarget
	if err := db.Order("id").Find(&targets).Error; err != nil {
		return result, fmt.Errorf("list SCIM targets: %w", err)
	}
	for _, target := range targets {
		if target.CredentialKeyVersion == cipher.CurrentVersion() {
			result.AlreadyCurrent++
			continue
		}
		plaintext, err := cipher.Decrypt(target.CredentialEnc, target.CredentialKeyVersion)
		if err != nil {
			return result, fmt.Errorf("SCIM target %s (key version %d): %w", target.ID, target.CredentialKeyVersion, err)
		}
		encrypted, version, err := cipher.Encrypt(plaintext)
		if err != nil {
			return result, fmt.Errorf("SCIM target %s: %w", target.ID, err)
		}
		if verified, err := cipher.Decrypt(encrypted, version); err != nil || verified != plaintext {
			return result, fmt.Errorf("SCIM target %s: re-encryption verification failed", target.ID)
		}
		if !dryRun {
			// The old ciphertext in the condition keeps a credential that was replaced meanwhile.
			update := db.Model(&models.SCIMTarget{}).
				Where("id = ? AND credential_enc = ?", target.ID, target.CredentialEnc).
				UpdateColumns(map[string]interface{}{"credential_enc": encrypted, "credential_key_version": version})
			if update.Error != nil {
				return result, fmt.Errorf("SCIM target %s: %w", target.ID, update.Error)
			}
			if update.RowsAffected == 0 {
				return result, fmt.Errorf("SCIM target %s changed during re-encryption; run the command again", target.ID)
			}
		}
		result.Migrated++
	}
	return result, nil
}
