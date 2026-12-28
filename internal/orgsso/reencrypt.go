package orgsso

import (
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/webhook"
)

// OIDCReencryptResult summarises one keyring rotation pass over OIDC provider secrets.
type OIDCReencryptResult struct {
	Migrated       int
	AlreadyCurrent int
	DryRun         bool
}

// ReencryptOIDCProviderSecrets moves encrypted OIDC client secrets to the cipher's current
// key version. It decrypts/verifies/encrypts/round-trips every non-current row before
// writing it, and is idempotent: a second run finds every row already current.
func ReencryptOIDCProviderSecrets(store Store, cipher *webhook.Cipher, dryRun bool) (OIDCReencryptResult, error) {
	result := OIDCReencryptResult{DryRun: dryRun}
	if cipher == nil || !cipher.Enabled() {
		return result, webhook.ErrEncryptionKeyMissing
	}
	versions, err := store.DistinctProviderSecretKeyVersions()
	if err != nil {
		return result, fmt.Errorf("read SSO secret key versions: %w", err)
	}
	for _, version := range versions {
		providers, listErr := store.ListProvidersBySecretKeyVersion(version)
		if listErr != nil {
			return result, fmt.Errorf("list SSO providers on key version %d: %w", version, listErr)
		}
		if version == cipher.CurrentVersion() {
			result.AlreadyCurrent += len(providers)
			continue
		}
		if !cipher.CanDecryptVersion(version) {
			return result, fmt.Errorf("%w: SSO providers use key version %d, configured versions are %v",
				webhook.ErrUnknownKeyVersion, version, cipher.Versions())
		}
		for i := range providers {
			provider := providers[i]
			plaintext, decryptErr := cipher.Decrypt(provider.OIDCClientSecretEnc, version)
			if decryptErr != nil {
				return result, fmt.Errorf("SSO provider %s (key version %d): %w", provider.ID, version, decryptErr)
			}
			encrypted, newVersion, encryptErr := cipher.Encrypt(plaintext)
			if encryptErr != nil {
				return result, fmt.Errorf("SSO provider %s: %w", provider.ID, encryptErr)
			}
			verified, verifyErr := cipher.Decrypt(encrypted, newVersion)
			if verifyErr != nil || verified != plaintext {
				return result, fmt.Errorf("SSO provider %s: re-encryption verification failed", provider.ID)
			}
			if !dryRun {
				if updateErr := store.UpdateProviderSecretEncryption(provider.ID, encrypted, newVersion); updateErr != nil {
					return result, fmt.Errorf("SSO provider %s: %w", provider.ID, updateErr)
				}
			}
			result.Migrated++
		}
	}
	return result, nil
}
