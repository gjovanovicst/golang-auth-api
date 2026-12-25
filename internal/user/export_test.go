package user

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/dto"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/datatypes"
)

func TestBuildProfileExportCarriesNoSecretMaterial(t *testing.T) {
	now := time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)
	user := &models.User{
		ID:                  uuid.New(),
		OrganizationID:      uuid.New(),
		Email:               "user@example.com",
		EmailVerified:       true,
		PasswordHash:        "bcrypt-hash-secret",
		Name:                "User One",
		TwoFAEnabled:        true,
		TwoFAMethod:         "totp",
		TwoFASecret:         "totp-secret",
		TwoFARecoveryCodes:  datatypes.JSON(`["recovery-code-1","recovery-code-2"]`),
		BackupEmail:         "backup@example.com",
		BackupEmailVerified: true,
		PhoneNumber:         "+381600000000",
		PhoneVerified:       true,
		PasswordHistory:     datatypes.JSON(`["old-hash-secret"]`),
		CreatedAt:           now.Add(-time.Hour),
		UpdatedAt:           now,
		SocialAccounts: []models.SocialAccount{{
			Provider:       "github",
			ProviderUserID: "github-provider-user-id",
			Email:          "gh@example.com",
			Name:           "GitHub User",
			AccessToken:    "social-access-token",
			RefreshToken:   "social-refresh-token",
			CreatedAt:      now.Add(-30 * time.Minute),
		}},
	}

	roles := []dto.ProfileExportRole{{AppID: uuid.New(), AppName: "Default App", Role: "member", AssignedAt: now}}
	passkeys := []dto.ProfileExportPasskey{{Name: "Laptop", Transports: "internal", CreatedAt: now}}
	sessions := []dto.ProfileExportSession{{IPAddress: "203.0.113.10", UserAgent: "Mozilla/5.0", CreatedAt: now.Format(time.RFC3339), LastActive: now.Format(time.RFC3339)}}

	export := buildProfileExport(user, roles, passkeys, nil, nil, 2, sessions, now)
	raw, err := json.Marshal(export)
	if err != nil {
		t.Fatalf("marshal export: %v", err)
	}
	jsonText := string(raw)

	for _, forbidden := range []string{
		"bcrypt-hash-secret", "old-hash-secret", "totp-secret", "recovery-code-1", "recovery-code-2",
		"social-access-token", "social-refresh-token", "github-provider-user-id",
		"password_hash", "two_fa_secret", "recovery_codes", "password_history",
		"access_token", "refresh_token", "credential_id", "public_key", "token_hash",
	} {
		if strings.Contains(jsonText, forbidden) {
			t.Fatalf("export leaks %q: %s", forbidden, jsonText)
		}
	}

	for _, expected := range []string{
		`"email":"user@example.com"`,
		`"two_fa":{"enabled":true,"method":"totp","backup_email_set":true,"backup_email_verified":true,"trusted_device_count":2}`,
		`"provider":"github"`,
		`"linked_at"`,
		`"name":"Laptop"`,
		`"role":"member"`,
		`"ip_address":"203.0.113.10"`,
		`"user_agent":"Mozilla/5.0"`,
		`"exported_at"`,
	} {
		if !strings.Contains(jsonText, expected) {
			t.Fatalf("export is missing %s: %s", expected, jsonText)
		}
	}

	if len(export.SocialAccounts) != 1 || len(export.Passkeys) != 1 || len(export.Roles) != 1 || len(export.Sessions) != 1 {
		t.Fatalf("unexpected section sizes: %+v", export)
	}
}

func TestBuildProfileExportUsesEmptyArrays(t *testing.T) {
	user := &models.User{ID: uuid.New(), OrganizationID: uuid.New(), Email: "empty@example.com"}
	export := buildProfileExport(user, nil, nil, nil, nil, 0, nil, time.Now().UTC())

	raw, err := json.Marshal(export)
	if err != nil {
		t.Fatalf("marshal export: %v", err)
	}
	jsonText := string(raw)
	for _, expected := range []string{`"social_accounts":[]`, `"passkeys":[]`, `"memberships":[]`, `"team_memberships":[]`, `"roles":[]`, `"sessions":[]`} {
		if !strings.Contains(jsonText, expected) {
			t.Fatalf("empty export must use arrays, missing %s: %s", expected, jsonText)
		}
	}
}
