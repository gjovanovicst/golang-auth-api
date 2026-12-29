//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

// contractFixture is the shared input consumed by both the Go and TypeScript live
// contract suites. The user is created and verified here, once, so neither SDK test needs
// SMTP, Redis tokens or database access.
type contractFixture struct {
	BaseURL          string `json:"base_url"`
	AppID            string `json:"app_id"`
	Email            string `json:"email"`
	Password         string `json:"password"`
	WebhookSecret    string `json:"webhook_secret"`
	WebhookPayload   string `json:"webhook_payload"`
	WebhookSignature string `json:"webhook_signature"`
}

// TestContractFixture seeds a fresh verified user for the SDK live contract suites.
func TestContractFixture(t *testing.T) {
	if os.Getenv("CONTRACT_FIXTURE") == "" {
		t.Skip("set CONTRACT_FIXTURE=1 (or run `make contract-fixture`) to generate the shared SDK fixture")
	}

	// A missing .env is fine; CI supplies the variables directly.
	_ = godotenv.Load("../../.env")

	db := openDatabase(t)
	seedFixtures(t, db)

	c := newClient()
	waitForReady(t, c)

	email := fmt.Sprintf("sdk-contract-%s@example.com", uuid.NewString()[:8])
	password := testPassword

	res := c.call(t, http.MethodPost, "/register", map[string]any{
		"email":    email,
		"password": password,
	}, "")
	c.expect(t, res, http.StatusCreated, "contract fixture registration")

	userID := lookupUserID(t, db, email)
	if err := db.Exec("UPDATE users SET email_verified = true WHERE id = ?", userID).Error; err != nil {
		t.Fatalf("mark contract fixture email verified: %v", err)
	}

	fixture := contractFixture{
		BaseURL:          c.baseURL,
		AppID:            c.appID,
		Email:            email,
		Password:         password,
		WebhookSecret:    "whsec_test_secret",
		WebhookPayload:   `{"id":"evt_1","type":"user.registered"}`,
		WebhookSignature: "sha256=aadea9440217331e89af319cd26879b445820d279577cff5965d77ca2ec14ab9",
	}
	encoded, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatalf("encode contract fixture: %v", err)
	}

	path := os.Getenv("CONTRACT_FIXTURE_FILE")
	if path == "" {
		path = "../../sdk/contract/fixture.json"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create contract fixture directory: %v", err)
	}
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatalf("write contract fixture: %v", err)
	}
}
