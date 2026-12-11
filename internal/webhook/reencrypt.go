package webhook

import (
	"fmt"
	"log"
)

// ReencryptResult summarises one rotation pass.
type ReencryptResult struct {
	// Migrated counts endpoint secrets rewritten to the current key version.
	Migrated int
	// AlreadyCurrent counts endpoint secrets that were already on the current version.
	AlreadyCurrent int
	// DryRun records whether anything was written.
	DryRun bool
}

// ReencryptEndpointSecrets re-encrypts every endpoint secret written with an older key
// version using the current key. Each value is decrypted and verified before it is
// written, and the operation is idempotent: a second run finds nothing to migrate.
//
// The cipher must be configured with both the current and the previous key (see
// NewRotatingCipher); a version present in the table without a key is an error, because
// silently skipping it would leave undecryptable rows behind.
func ReencryptEndpointSecrets(repo *Repository, c *Cipher, dryRun bool) (ReencryptResult, error) {
	result := ReencryptResult{DryRun: dryRun}

	if c == nil || !c.Enabled() {
		return result, ErrEncryptionKeyMissing
	}

	versions, err := repo.DistinctSecretKeyVersions()
	if err != nil {
		return result, fmt.Errorf("failed to read stored key versions: %w", err)
	}

	for _, version := range versions {
		endpoints, listErr := repo.ListEndpointsByKeyVersion(version)
		if listErr != nil {
			return result, fmt.Errorf("failed to list endpoints on key version %d: %w", version, listErr)
		}

		if version == c.CurrentVersion() {
			result.AlreadyCurrent += len(endpoints)
			continue
		}
		if !c.CanDecryptVersion(version) {
			return result, fmt.Errorf("%w: rows use key version %d, configured versions are %v",
				ErrUnknownKeyVersion, version, c.Versions())
		}

		for i := range endpoints {
			endpoint := endpoints[i]

			plaintext, decryptErr := c.Decrypt(endpoint.SecretEnc, version)
			if decryptErr != nil {
				return result, fmt.Errorf("endpoint %s (key version %d): %w", endpoint.ID, version, decryptErr)
			}

			encrypted, newVersion, encryptErr := c.Encrypt(plaintext)
			if encryptErr != nil {
				return result, fmt.Errorf("endpoint %s: %w", endpoint.ID, encryptErr)
			}

			// Prove the new ciphertext round-trips before touching the row.
			verified, verifyErr := c.Decrypt(encrypted, newVersion)
			if verifyErr != nil || verified != plaintext {
				return result, fmt.Errorf("endpoint %s: re-encryption verification failed", endpoint.ID)
			}

			if !dryRun {
				if updateErr := repo.UpdateEndpointSecretEncryption(endpoint.ID, encrypted, newVersion); updateErr != nil {
					return result, fmt.Errorf("endpoint %s: %w", endpoint.ID, updateErr)
				}
			}
			result.Migrated++
		}
	}

	if !dryRun && result.Migrated > 0 {
		log.Printf("[webhook] re-encrypted %d secret(s) to key version %d", result.Migrated, c.CurrentVersion())
	}

	return result, nil
}
