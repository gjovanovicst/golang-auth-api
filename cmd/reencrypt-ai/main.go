// Command reencrypt-ai re-encrypts stored deployment and organisation AI provider keys with
// the current encryption key after a keyring rotation.
//
// It reads the same environment as the API:
//
//	WEBHOOK_SECRET_ENCRYPTION_KEY            the new key (written for every migrated row)
//	WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION    version stored on new rows (default 1)
//	WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS   the old key, used only to read old rows
//	WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION
//
// Run with -dry-run first: it reports how many keys would move without writing.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/database"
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

	store := ai.NewGormAIKeyStore(database.DB)
	result, err := ai.ReencryptAISecrets(context.Background(), store, cipher, *dryRun)
	if err != nil {
		fail("re-encryption failed: %v", err)
	}

	mode := "applied"
	if result.DryRun {
		mode = "dry run"
	}
	fmt.Printf("AI secret rotation (%s, current key version %d)\n", mode, cipher.CurrentVersion())
	fmt.Printf("  deployment migrated:          %d\n", result.DeploymentMigrated)
	fmt.Printf("  deployment already current:   %d\n", result.DeploymentAlreadyCurrent)
	fmt.Printf("  organisations migrated:       %d\n", result.OrganizationsMigrated)
	fmt.Printf("  organisations already current:%d\n", result.OrganizationsAlreadyCurrent)

	if result.DryRun && result.DeploymentMigrated+result.OrganizationsMigrated > 0 {
		fmt.Println("\nRe-run without -dry-run to write the new ciphertext.")
	}
	if result.DeploymentMigrated+result.DeploymentAlreadyCurrent+result.OrganizationsMigrated+result.OrganizationsAlreadyCurrent == 0 {
		fmt.Println("\nNo encrypted AI provider keys found; nothing to do.")
	}
}

// fail prints one line to stderr and exits non-zero. Kept separate from the log package
// so environment-derived text is never interpreted as a log directive.
func fail(format string, args ...interface{}) {
	fmt.Fprintf(os.Stderr, "reencrypt-ai: "+format+"\n", args...)
	os.Exit(1)
}
