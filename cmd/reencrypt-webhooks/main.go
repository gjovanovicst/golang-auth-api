// Command reencrypt-webhooks re-encrypts stored webhook signing secrets with the current
// encryption key after a key rotation.
//
// It reads the same environment as the API:
//
//	WEBHOOK_SECRET_ENCRYPTION_KEY            the new key (written for every migrated row)
//	WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION    version stored on new rows (default 1)
//	WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS   the old key, used only to read old rows
//	WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION
//
// Run it with -dry-run first: it reports how many rows would move without writing.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strconv"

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

	cipher, err := webhook.NewRotatingCipher(
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY"),
		envVersion("WEBHOOK_SECRET_ENCRYPTION_KEY_VERSION", webhook.CurrentSecretKeyVersion),
		os.Getenv("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS"),
		envVersion("WEBHOOK_SECRET_ENCRYPTION_KEY_PREVIOUS_VERSION", 0),
	)
	if err != nil {
		log.Fatalf("invalid webhook key configuration: %v", err)
	}
	if cipher == nil {
		log.Fatal("WEBHOOK_SECRET_ENCRYPTION_KEY is not set")
	}

	repo := webhook.NewRepository(database.DB)

	result, err := webhook.ReencryptEndpointSecrets(repo, cipher, *dryRun)
	if err != nil {
		log.Fatalf("re-encryption failed: %v", err)
	}

	mode := "applied"
	if result.DryRun {
		mode = "dry run"
	}

	fmt.Printf("webhook secret rotation (%s, current key version %d)\n", mode, cipher.CurrentVersion())
	fmt.Printf("  migrated:         %d\n", result.Migrated)
	fmt.Printf("  already current:  %d\n", result.AlreadyCurrent)

	if result.DryRun && result.Migrated > 0 {
		fmt.Println("\nRe-run without -dry-run to write the new ciphertext.")
	}
	if result.Migrated == 0 && result.AlreadyCurrent == 0 {
		fmt.Println("\nNo encrypted webhook secrets found; nothing to do.")
	}
}

// envVersion parses a version variable, falling back when it is unset.
func envVersion(key string, fallback int16) int16 {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}

	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 || value > 32767 {
		log.Fatalf("%s must be an integer between 0 and 32767, got %q", key, raw)
	}
	return int16(value)
}
