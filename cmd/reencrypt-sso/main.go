// Command reencrypt-sso re-encrypts stored OIDC provider client secrets, application SAML IdP
// signing keys and SCIM target credentials with the current encryption key after a key rotation.
//
// It reads the same environment as the API:
//
//	WEBHOOK_SECRET_ENCRYPTION_KEY            the new key (written for every migrated row)
//	WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION    version stored on new rows (default 1)
//	WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS   the old key, used only to read old rows
//	WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION
//
// Run with -dry-run first: it reports how many secrets and keys would move without writing.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/gjovanovicst/auth_api/internal/database"
	"github.com/gjovanovicst/auth_api/internal/orgsso"
	"github.com/gjovanovicst/auth_api/internal/provisioning"
	"github.com/gjovanovicst/auth_api/internal/samlidp"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/joho/godotenv"
	"gorm.io/gorm/logger"
)

func main() {
	dryRun := flag.Bool("dry-run", false, "report what would change without writing")
	flag.Parse()

	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, relying on environment variables")
	}

	database.ConnectDatabaseWithLogLevel(logger.Warn)

	currentVersion, err := webhook.ParseKeyVersion(
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION"),
		webhook.CurrentSecretKeyVersion,
	)
	if err != nil {
		fail("invalid WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION: %v", err)
	}
	previousVersion, err := webhook.ParseKeyVersion(
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION"),
		0,
	)
	if err != nil {
		fail("invalid WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION: %v", err)
	}

	cipher, err := webhook.NewRotatingCipher(
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY"),
		currentVersion,
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS"),
		previousVersion,
	)
	if err != nil {
		fail("invalid encryption key configuration: %v", err)
	}
	if cipher == nil {
		fail("WEBHOOK_SECRET_ENCRYPTION_KEY is not set")
	}

	store := orgsso.NewGormStore(database.DB)
	result, err := orgsso.ReencryptOIDCProviderSecrets(store, cipher, *dryRun)
	if err != nil {
		fail("re-encryption failed: %v", err)
	}

	samlResult, err := samlidp.ReencryptSigningKeys(
		context.Background(), samlidp.NewGORMStore(database.DB), cipher, *dryRun)
	if err != nil {
		fail("SAML IdP signing-key re-encryption failed: %v", err)
	}

	targetResult, err := provisioning.ReencryptCredentials(database.DB, cipher, *dryRun)
	if err != nil {
		fail("SCIM target credential re-encryption failed: %v", err)
	}

	mode := "applied"
	if *dryRun {
		mode = "dry run"
	}
	fmt.Printf("OIDC secret rotation (%s, current key version %d)\n", mode, cipher.CurrentVersion())
	fmt.Printf("  migrated:         %d\n", result.Migrated)
	fmt.Printf("  already current:  %d\n", result.AlreadyCurrent)

	fmt.Printf("SAML IdP signing-key rotation (%s, current key version %d)\n", mode, cipher.CurrentVersion())
	fmt.Printf("  migrated:         %d\n", samlResult.Migrated)
	fmt.Printf("  already current:  %d\n", samlResult.AlreadyCurrent)

	fmt.Printf("SCIM target credential rotation (%s, current key version %d)\n", mode, cipher.CurrentVersion())
	fmt.Printf("  migrated:         %d\n", targetResult.Migrated)
	fmt.Printf("  already current:  %d\n", targetResult.AlreadyCurrent)

	if *dryRun && result.Migrated+samlResult.Migrated+targetResult.Migrated > 0 {
		fmt.Println("\nRe-run without -dry-run to write the new ciphertext.")
	}
}

// fail prints one line to stderr and exits non-zero. Kept separate from the log package
// so environment-derived text is never interpreted as a log directive.
func fail(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "reencrypt-sso: "+format+"\n", args...)
	os.Exit(1)
}
