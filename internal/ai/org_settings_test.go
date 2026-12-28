package ai

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type memoryOrganizationSettingsStore struct {
	rows map[uuid.UUID]*models.OrganizationAISettings
}

func newMemoryOrganizationSettingsStore() *memoryOrganizationSettingsStore {
	return &memoryOrganizationSettingsStore{rows: map[uuid.UUID]*models.OrganizationAISettings{}}
}

func (s *memoryOrganizationSettingsStore) Load(_ context.Context, organizationID uuid.UUID) (*models.OrganizationAISettings, error) {
	if row := s.rows[organizationID]; row != nil {
		copyRow := *row
		return &copyRow, nil
	}
	return nil, nil
}

func (s *memoryOrganizationSettingsStore) Save(_ context.Context, row *models.OrganizationAISettings) error {
	copyRow := *row
	s.rows[row.OrganizationID] = &copyRow
	return nil
}

func TestOrganizationSettingsDefaultView(t *testing.T) {
	orgID := uuid.New()
	service := NewOrganizationSettingsService(newMemoryOrganizationSettingsStore(), nil, nil)
	view, err := service.GetView(context.Background(), orgID)
	if err != nil {
		t.Fatal(err)
	}
	if view.OrganizationID != orgID || view.Stored || !view.Enabled || view.Mode != models.OrganizationAIModeDefault ||
		view.MaxOutputTokens != OrganizationAIDefaultMaxOutputTokens || view.Temperature != OrganizationAIDefaultTemperature ||
		view.TimeoutSeconds != OrganizationAIDefaultTimeoutSeconds || view.WarningThresholdPercent != OrganizationAIDefaultWarningPercent {
		t.Fatalf("unexpected default view: %+v", view)
	}
	if view.HasAPIKey {
		t.Fatal("default view must not have a key")
	}
}

func TestOrganizationSettingsSaveEncryptsAndPreservesKey(t *testing.T) {
	store := newMemoryOrganizationSettingsStore()
	orgID := uuid.New()
	cipher := testCipher(t)
	service := NewOrganizationSettingsService(store, cipher, nil)
	secret := "org-ai-secret-key"
	view, err := service.Save(context.Background(), orgID, OrganizationSettingsInput{
		Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "anthropic", Model: "claude-test",
		APIKey: secret, MaxOutputTokens: 512, Temperature: 0.1, TimeoutSeconds: 30,
		DailyTokenBudget: 1000, MonthlyTokenBudget: 20000, PerAdminDailyTokenLimit: 250, WarningThresholdPercent: 75,
	}, "owner")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if !view.Stored || !view.HasAPIKey || view.Mode != models.OrganizationAIModeBYO || view.DailyTokenBudget != 1000 || view.WarningThresholdPercent != 75 {
		t.Fatalf("unexpected view: %+v", view)
	}
	if strings.Contains(fmt.Sprintf("%+v", view), secret) {
		t.Fatal("view leaked the plaintext key")
	}
	row := store.rows[orgID]
	if row.APIKeyEnc == "" || row.APIKeyEnc == secret {
		t.Fatal("key was not encrypted at rest")
	}
	decoded, err := base64.StdEncoding.DecodeString(row.APIKeyEnc)
	if err != nil {
		t.Fatal(err)
	}
	decrypted, err := cipher.Decrypt(decoded, row.APIKeyKeyVersion)
	if err != nil || decrypted != secret {
		t.Fatalf("stored key did not decrypt: %q err=%v", decrypted, err)
	}
	previous := row.APIKeyEnc
	if _, err := service.Save(context.Background(), orgID, OrganizationSettingsInput{
		Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "anthropic", Model: "claude-test",
		MaxOutputTokens: 512, Temperature: 0.1, TimeoutSeconds: 30,
	}, "owner"); err != nil {
		t.Fatal(err)
	}
	if store.rows[orgID].APIKeyEnc != previous {
		t.Fatal("empty key should preserve the stored key")
	}
	if _, err := service.Save(context.Background(), orgID, OrganizationSettingsInput{
		Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "anthropic", Model: "claude-test",
		ClearAPIKey: true, MaxOutputTokens: 512, Temperature: 0.1, TimeoutSeconds: 30,
	}, "owner"); err != nil {
		t.Fatal(err)
	}
	if store.rows[orgID].APIKeyEnc != "" || store.rows[orgID].APIKeyKeyVersion != 0 {
		t.Fatal("clear key did not clear ciphertext")
	}
}

func TestOrganizationSettingsValidation(t *testing.T) {
	service := NewOrganizationSettingsService(newMemoryOrganizationSettingsStore(), testCipher(t), nil)
	orgID := uuid.New()
	base := OrganizationSettingsInput{Enabled: true, Mode: models.OrganizationAIModeDefault, TimeoutSeconds: 60, MaxOutputTokens: 1024, Temperature: 0.2}
	cases := []struct {
		name  string
		input OrganizationSettingsInput
	}{
		{"bad mode", func() OrganizationSettingsInput { in := base; in.Mode = "own"; return in }()},
		{"bad provider", func() OrganizationSettingsInput { in := base; in.Provider = "unknown"; return in }()},
		{"public http", func() OrganizationSettingsInput { in := base; in.BaseURL = "http://example.com/v1"; return in }()},
		{"negative budget", func() OrganizationSettingsInput { in := base; in.DailyTokenBudget = -1; return in }()},
		{"bad warning", func() OrganizationSettingsInput { in := base; in.WarningThresholdPercent = 101; return in }()},
		{"bad max tokens", func() OrganizationSettingsInput { in := base; in.MaxOutputTokens = 40000; return in }()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := service.Save(context.Background(), orgID, tc.input, "owner"); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
	if _, err := service.Save(context.Background(), orgID, OrganizationSettingsInput{
		Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "anthropic", Model: "claude-test", APIKey: "x", MaxOutputTokens: 1024, TimeoutSeconds: 60,
	}, "owner"); err != nil {
		t.Fatalf("cipher was available, save should pass: %v", err)
	}
}

func TestOrganizationSettingsTestConnectionSafeErrors(t *testing.T) {
	store := newMemoryOrganizationSettingsStore()
	orgID := uuid.New()
	service := NewOrganizationSettingsService(store, testCipher(t), nil)

	store.rows[orgID] = &models.OrganizationAISettings{OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1"}
	if _, err := service.TestConnection(context.Background(), orgID); err == nil || !strings.Contains(err.Error(), "model") {
		t.Fatalf("incomplete BYO provider error=%v", err)
	}
	store.rows[orgID].Enabled = false
	if _, err := service.TestConnection(context.Background(), orgID); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("disabled org error=%v", err)
	}
	store.rows[orgID] = &models.OrganizationAISettings{
		OrganizationID: orgID, Enabled: true, Mode: models.OrganizationAIModeBYO, Provider: "openai-compatible",
		BaseURL: "http://localhost:11434/v1", Model: "llama3.1", APIKeyEnc: "not-base64",
	}
	if _, err := service.TestConnection(context.Background(), orgID); err == nil || !strings.Contains(err.Error(), "corrupt") {
		t.Fatalf("corrupt key error=%v", err)
	}
}
