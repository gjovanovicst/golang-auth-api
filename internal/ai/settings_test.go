package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
)

type memorySettingsStore struct {
	row *models.AISettings
}

func (s *memorySettingsStore) Load(context.Context) (*models.AISettings, error) {
	if s.row == nil {
		return nil, nil
	}
	copyRow := *s.row
	return &copyRow, nil
}

func (s *memorySettingsStore) Save(_ context.Context, row *models.AISettings) error {
	copyRow := *row
	s.row = &copyRow
	return nil
}

func testCipher(t *testing.T) *webhook.Cipher {
	t.Helper()
	cipher, err := webhook.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	return cipher
}

func envFunc(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestSettingsEnvPrecedenceAndKeyNeverExposed(t *testing.T) {
	cipher := testCipher(t)
	storedPlaintext := "stored-secret-key"
	encrypted, version, err := cipher.Encrypt(storedPlaintext)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	store := &memorySettingsStore{row: &models.AISettings{
		ID: models.AISettingsRowID, Enabled: true, Provider: "anthropic",
		BaseURL: "https://api.anthropic.com/v1", Model: "db-model",
		APIKeyEnc: base64.StdEncoding.EncodeToString(encrypted), APIKeyKeyVersion: version,
		MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}}
	service := NewSettingsService(store, cipher)
	envSecret := "env-secret-key"
	service.Env = envFunc(map[string]string{
		"AI_PROVIDER": "openai-compatible",
		"AI_BASE_URL": "http://localhost:11434/v1",
		"AI_MODEL":    "env-model",
		"AI_API_KEY":  envSecret,
	})
	view, err := service.GetView(context.Background())
	if err != nil {
		t.Fatalf("view: %v", err)
	}
	if view.Provider != "openai-compatible" || view.ProviderSource != "env" || view.Model != "env-model" || view.BaseURL != "http://localhost:11434/v1" {
		t.Fatalf("env did not win: %+v", view)
	}
	if view.APIKeyStatus != "env" || !view.HasAPIKey || !view.Usable {
		t.Fatalf("expected env key and usable assistant: %+v", view)
	}
	rendered := fmt.Sprintf("%+v", *view)
	if strings.Contains(rendered, envSecret) || strings.Contains(rendered, storedPlaintext) {
		t.Fatalf("view leaked a key: %s", rendered)
	}

	// Remove the env key: the encrypted stored key is used and remains unreachable in view.
	service.Env = envFunc(nil)
	view, err = service.GetView(context.Background())
	if err != nil {
		t.Fatalf("view stored: %v", err)
	}
	if view.APIKeyStatus != "stored" || !view.HasAPIKey {
		t.Fatalf("expected stored key: %+v", view)
	}
	if rendered := fmt.Sprintf("%+v", *view); strings.Contains(rendered, storedPlaintext) {
		t.Fatalf("view leaked the stored key: %s", rendered)
	}

	service.Env = envFunc(map[string]string{"AI_ENABLED": "false"})
	view, err = service.GetView(context.Background())
	if err != nil {
		t.Fatalf("view disabled: %v", err)
	}
	if view.Enabled || view.EnabledSource != "env" || view.Usable {
		t.Fatalf("env AI_ENABLED should disable: %+v", view)
	}
}

func TestSettingsSaveEncryptsAndPreservesKey(t *testing.T) {
	cipher := testCipher(t)
	store := &memorySettingsStore{}
	service := NewSettingsService(store, cipher)
	service.Env = envFunc(nil)
	secret := "ai-secret-key-value"
	view, err := service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1",
		Model: "llama3.1", APIKey: secret, MaxOutputTokens: 512, Temperature: 0.1, TimeoutSeconds: 30,
	}, "super")
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if store.row.APIKeyEnc == "" || store.row.APIKeyEnc == secret || store.row.APIKeyEnc == base64.StdEncoding.EncodeToString([]byte(secret)) {
		t.Fatalf("key was not encrypted at rest")
	}
	decoded, _ := base64.StdEncoding.DecodeString(store.row.APIKeyEnc)
	decrypted, err := cipher.Decrypt(decoded, store.row.APIKeyKeyVersion)
	if err != nil || decrypted != secret {
		t.Fatalf("stored ciphertext does not decrypt to the key: %q err=%v", decrypted, err)
	}
	if strings.Contains(fmt.Sprintf("%+v", *view), secret) {
		t.Fatal("saved view leaked the key")
	}
	if view.Provider != "openai-compatible" || view.MaxOutputTokens != 512 || !view.Usable {
		t.Fatalf("unexpected saved view: %+v", view)
	}

	previousCiphertext := store.row.APIKeyEnc
	if _, err := service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1",
		Model: "llama3.1", MaxOutputTokens: 512, Temperature: 0.1, TimeoutSeconds: 30,
	}, "super"); err != nil {
		t.Fatalf("save without key: %v", err)
	}
	if store.row.APIKeyEnc != previousCiphertext {
		t.Fatal("an empty API key field must preserve the stored key")
	}
	if _, err := service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1",
		Model: "llama3.1", ClearAPIKey: true, MaxOutputTokens: 512, Temperature: 0.1, TimeoutSeconds: 30,
	}, "super"); err != nil {
		t.Fatalf("clear key save: %v", err)
	}
	if store.row.APIKeyEnc != "" || store.row.APIKeyKeyVersion != 0 {
		t.Fatalf("clear key did not clear ciphertext")
	}
}

func TestSettingsUsabilityAndValidation(t *testing.T) {
	service := NewSettingsService(&memorySettingsStore{}, nil)
	service.Env = envFunc(nil)
	view, err := service.GetView(context.Background())
	if err != nil {
		t.Fatalf("initial view: %v", err)
	}
	if view.Usable || view.Enabled {
		t.Fatalf("default settings must be disabled/unusable: %+v", view)
	}

	// Local Ollama-style endpoint works without a key.
	view, err = service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1",
		Model: "llama3.1", MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}, "super")
	if err != nil {
		t.Fatalf("local save: %v", err)
	}
	if !view.Usable || view.Warning == "" {
		t.Fatalf("local provider without a key should be usable with an http warning: %+v", view)
	}

	// Anthropic requires a key.
	view, err = service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "anthropic", Model: "claude-test",
		MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}, "super")
	if err != nil {
		t.Fatalf("anthropic save: %v", err)
	}
	if view.Usable || !strings.Contains(view.UsableReason, "API key") {
		t.Fatalf("anthropic without a key must be unusable: %+v", view)
	}

	if _, err := service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "openai-compatible", BaseURL: "http://example.com/v1", Model: "x",
		MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}, "super"); err == nil {
		t.Fatal("public http base URL must be rejected")
	}
	if _, err := service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "unknown-provider", Model: "x",
		MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}, "super"); err == nil {
		t.Fatal("unknown provider must be rejected")
	}
	if _, err := service.Save(context.Background(), SettingsInput{
		Enabled: true, Provider: "openai-compatible", BaseURL: "http://localhost:11434/v1", Model: "x",
		APIKey: "cannot-encrypt-without-keyring", MaxOutputTokens: 1024, Temperature: 0.2, TimeoutSeconds: 60,
	}, "super"); err == nil {
		t.Fatal("storing a key without an encryption key must fail")
	}
}
