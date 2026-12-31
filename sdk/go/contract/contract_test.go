//go:build contract

package contract_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gjovanovicst/golang-auth-api/sdk/go/authapi"
)

type contractFixture struct {
	BaseURL          string   `json:"base_url"`
	AppID            string   `json:"app_id"`
	Email            string   `json:"email"`
	Password         string   `json:"password"`
	WebhookSecret    string   `json:"webhook_secret"`
	WebhookPayload   string   `json:"webhook_payload"`
	WebhookSignature string   `json:"webhook_signature"`
	MagicLinkTokens  []string `json:"magic_link_tokens"`
}

func loadContractFixture(t *testing.T) contractFixture {
	t.Helper()
	path := os.Getenv("CONTRACT_FIXTURE_FILE")
	if path == "" {
		path = filepath.Join("..", "..", "contract", "fixture.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read contract fixture %s (run `make contract-fixture` first): %v", path, err)
	}
	var fixture contractFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode contract fixture %s: %v", path, err)
	}
	if fixture.BaseURL == "" || fixture.AppID == "" || fixture.Email == "" || fixture.Password == "" {
		t.Fatal("contract fixture is missing base_url/app_id/email/password")
	}
	return fixture
}

func TestPublicSDKContract(t *testing.T) {
	fixture := loadContractFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	client, err := authapi.New(fixture.BaseURL, fixture.AppID)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	login, err := client.Login(ctx, fixture.Email, fixture.Password)
	if err != nil {
		t.Fatalf("contract login: %v", err)
	}
	if login.Challenge != nil || login.Tokens == nil {
		t.Fatalf("contract fixture unexpectedly requires 2FA: %+v", login)
	}

	profile, err := client.Profile(ctx)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.Email != fixture.Email {
		t.Fatalf("profile email = %q, want %q", profile.Email, fixture.Email)
	}

	if _, err := client.UpdateProfile(ctx, authapi.ProfileUpdate{Name: "SDK Contract User"}); err != nil {
		t.Fatalf("update profile: %v", err)
	}
	if _, err := client.Sessions(ctx); err != nil {
		t.Fatalf("sessions: %v", err)
	}
	if _, err := client.SocialAccounts(ctx); err != nil {
		t.Fatalf("social accounts: %v", err)
	}
	if _, err := client.TrustedDevices(ctx); err != nil {
		t.Fatalf("trusted devices: %v", err)
	}
	if _, err := client.Passkeys(ctx); err != nil {
		t.Fatalf("passkeys: %v", err)
	}
	if _, err := client.BackupEmailStatus(ctx); err != nil {
		t.Fatalf("backup email status: %v", err)
	}
	if _, err := client.PhoneStatus(ctx); err != nil {
		t.Fatalf("phone status: %v", err)
	}

	page, err := client.ActivityLogs(ctx, authapi.ActivityLogQuery{Limit: 5})
	if err != nil {
		t.Fatalf("activity logs: %v", err)
	}
	if page.Pagination.Limit == 0 {
		t.Fatalf("activity log pagination was not populated: %+v", page.Pagination)
	}
	if _, err := client.ActivityLogEventTypes(ctx); err != nil {
		t.Fatalf("activity log event types: %v", err)
	}
	if _, err := client.ExportActivityLogs(ctx, authapi.ActivityLogExportQuery{Format: "json"}); err != nil {
		t.Fatalf("activity log JSON export: %v", err)
	}

	if _, err := client.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	badClient, err := authapi.New(fixture.BaseURL, fixture.AppID)
	if err != nil {
		t.Fatalf("new bad-password client: %v", err)
	}
	if _, err := badClient.Login(ctx, fixture.Email, fixture.Password+"-wrong"); !authapi.IsStatus(err, http.StatusUnauthorized) {
		t.Fatalf("wrong password error = %v, want HTTP 401", err)
	}

	if got := authapi.SignWebhookPayload(fixture.WebhookSecret, []byte(fixture.WebhookPayload)); got != fixture.WebhookSignature {
		t.Fatalf("webhook signature = %q, want %q", got, fixture.WebhookSignature)
	}
	if !authapi.VerifyWebhookSignature(fixture.WebhookSecret, []byte(fixture.WebhookPayload), fixture.WebhookSignature) {
		t.Fatal("fixture webhook signature did not verify")
	}

	if err := client.Logout(ctx); err != nil {
		t.Fatalf("logout: %v", err)
	}

	if len(fixture.MagicLinkTokens) < 3 {
		t.Fatalf("contract fixture has %d magic-link tokens, want 3", len(fixture.MagicLinkTokens))
	}
	magicClient, err := authapi.New(fixture.BaseURL, fixture.AppID)
	if err != nil {
		t.Fatalf("new magic-link client: %v", err)
	}
	magicTokens, err := magicClient.VerifyMagicLink(ctx, fixture.MagicLinkTokens[0])
	if err != nil {
		t.Fatalf("magic-link verify: %v", err)
	}
	if magicTokens == nil || magicTokens.AccessToken == "" {
		t.Fatalf("magic-link login returned no tokens: %+v", magicTokens)
	}
	if _, err := magicClient.Profile(ctx); err != nil {
		t.Fatalf("profile after magic-link login: %v", err)
	}
	if err := magicClient.Logout(ctx); err != nil {
		t.Fatalf("magic-link logout: %v", err)
	}
}
