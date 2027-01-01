package samlidp

import (
	"context"
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
)

// SigningKeyStore reads and rewrites encrypted IdP signing keys.
type SigningKeyStore interface {
	ListSigningKeys(ctx context.Context) ([]models.SAMLIdPConfig, error)
	// UpdateSigningKeyEncryption replaces the ciphertext of the key that config describes. It
	// returns false when that key was rotated or re-encrypted in the meantime.
	UpdateSigningKeyEncryption(ctx context.Context, config models.SAMLIdPConfig, ciphertext []byte, version int16) (bool, error)
}

// ReencryptResult counts signing keys by outcome.
type ReencryptResult struct {
	Migrated       int
	AlreadyCurrent int
}

// ReencryptSigningKeys moves every stored SAML IdP signing key to the current encryption key.
// The signing key and its certificate do not change, so service providers are not affected.
// Every new ciphertext is decrypted and compared before it is written; a dry run writes nothing.
func ReencryptSigningKeys(
	ctx context.Context,
	store SigningKeyStore,
	cipher *webhook.Cipher,
	dryRun bool,
) (ReencryptResult, error) {
	var result ReencryptResult
	if cipher == nil || !cipher.Enabled() {
		return result, webhook.ErrEncryptionKeyMissing
	}
	configs, err := store.ListSigningKeys(ctx)
	if err != nil {
		return result, fmt.Errorf("list SAML IdP signing keys: %w", err)
	}
	for _, config := range configs {
		if config.SigningKeyKeyVersion == cipher.CurrentVersion() {
			result.AlreadyCurrent++
			continue
		}
		plaintext, err := cipher.Decrypt(config.SigningKeyEnc, config.SigningKeyKeyVersion)
		if err != nil {
			return result, fmt.Errorf("application %s (key version %d): %w",
				config.ApplicationID, config.SigningKeyKeyVersion, err)
		}
		encrypted, version, err := cipher.Encrypt(plaintext)
		if err != nil {
			return result, fmt.Errorf("application %s: %w", config.ApplicationID, err)
		}
		if verified, err := cipher.Decrypt(encrypted, version); err != nil || verified != plaintext {
			return result, fmt.Errorf("application %s: re-encryption verification failed", config.ApplicationID)
		}
		if !dryRun {
			updated, err := store.UpdateSigningKeyEncryption(ctx, config, encrypted, version)
			if err != nil {
				return result, fmt.Errorf("application %s: %w", config.ApplicationID, err)
			}
			if !updated {
				return result, fmt.Errorf("application %s: the signing key changed during re-encryption; run the command again",
					config.ApplicationID)
			}
		}
		result.Migrated++
	}
	return result, nil
}
