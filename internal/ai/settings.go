package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/spf13/viper"
	"gorm.io/gorm"
)

// SettingsStore persists the single deployment-wide AI settings row.
type SettingsStore interface {
	Load(ctx context.Context) (*models.AISettings, error)
	Save(ctx context.Context, settings *models.AISettings) error
}

// GormSettingsStore is the production SettingsStore backed by ai_settings.
type GormSettingsStore struct {
	DB *gorm.DB
}

func (s *GormSettingsStore) Load(ctx context.Context) (*models.AISettings, error) {
	var row models.AISettings
	err := s.DB.WithContext(ctx).Where("id = ?", models.AISettingsRowID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *GormSettingsStore) Save(ctx context.Context, settings *models.AISettings) error {
	settings.ID = models.AISettingsRowID
	return s.DB.WithContext(ctx).Save(settings).Error
}

// SettingsInput is the super-admin form input. APIKey is write-only; empty keeps the
// stored key unless ClearAPIKey is true.
type SettingsInput struct {
	Enabled         bool
	Provider        string
	BaseURL         string
	Model           string
	APIKey          string
	ClearAPIKey     bool
	APIVersion      string
	MaxOutputTokens int
	Temperature     float64
	TimeoutSeconds  int
}

// SettingsView is the safe, key-free representation rendered to the admin GUI.
type SettingsView struct {
	Enabled          bool
	EnabledSource    string
	Provider         string
	ProviderSource   string
	BaseURL          string
	BaseURLSource    string
	Model            string
	ModelSource      string
	APIVersion       string
	APIVersionSource string
	MaxOutputTokens  int
	Temperature      float64
	TimeoutSeconds   int
	HasAPIKey        bool
	APIKeyStatus     string // env, stored, none
	APIKeySource     string
	HasStoredKey     bool
	Warning          string
	Usable           bool
	UsableReason     string
	UpdatedAt        time.Time
	UpdatedBy        string
}

// TestResult is the outcome of a provider connectivity probe.
type TestResult struct {
	Model   string
	Latency time.Duration
	Warning string
}

// SettingsService resolves AI provider settings with env > DB > default precedence and
// handles encrypted key storage and provider construction.
type SettingsService struct {
	Store  SettingsStore
	Cipher *webhook.Cipher
	Env    func(string) string
}

// NewSettingsService builds the settings service. Env defaults to viper.GetString.
func NewSettingsService(store SettingsStore, cipher *webhook.Cipher) *SettingsService {
	return &SettingsService{
		Store:  store,
		Cipher: cipher,
		Env:    viper.GetString,
	}
}

type resolvedSettings struct {
	view   SettingsView
	config ProviderConfig
}

func (s *SettingsService) env(key string) string {
	if s.Env == nil {
		return ""
	}
	return strings.TrimSpace(s.Env(key))
}

func (s *SettingsService) resolve(ctx context.Context) (*resolvedSettings, error) {
	row, err := s.Store.Load(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		row = &models.AISettings{
			ID:              models.AISettingsRowID,
			MaxOutputTokens: 1024,
			Temperature:     0.2,
			TimeoutSeconds:  60,
		}
	}
	view := SettingsView{
		Enabled:          row.Enabled,
		EnabledSource:    "db",
		Provider:         row.Provider,
		ProviderSource:   "db",
		BaseURL:          row.BaseURL,
		BaseURLSource:    "db",
		Model:            row.Model,
		ModelSource:      "db",
		APIVersion:       row.APIVersion,
		APIVersionSource: "db",
		MaxOutputTokens:  row.MaxOutputTokens,
		Temperature:      row.Temperature,
		TimeoutSeconds:   row.TimeoutSeconds,
		HasStoredKey:     row.APIKeyEnc != "",
		APIKeyStatus:     "none",
		APIKeySource:     "none",
		UpdatedAt:        row.UpdatedAt,
		UpdatedBy:        row.UpdatedBy,
	}
	if view.MaxOutputTokens <= 0 {
		view.MaxOutputTokens = 1024
	}
	if view.TimeoutSeconds <= 0 {
		view.TimeoutSeconds = 60
	}
	if view.Provider == "" {
		view.ProviderSource = "default"
	}
	if view.BaseURL == "" {
		view.BaseURLSource = "default"
	}
	if view.Model == "" {
		view.ModelSource = "default"
	}

	apiKey := ""
	if envEnabled := s.env("AI_ENABLED"); envEnabled != "" {
		if parsed, parseErr := strconv.ParseBool(envEnabled); parseErr == nil {
			view.Enabled = parsed
			view.EnabledSource = "env"
		} else {
			view.Enabled = false
			view.EnabledSource = "env"
			view.UsableReason = "AI_ENABLED in the environment is not a valid boolean"
		}
	}
	if envProvider := s.env("AI_PROVIDER"); envProvider != "" {
		view.Provider = strings.ToLower(envProvider)
		view.ProviderSource = "env"
	}
	if envBase := s.env("AI_BASE_URL"); envBase != "" {
		view.BaseURL = envBase
		view.BaseURLSource = "env"
	}
	if envModel := s.env("AI_MODEL"); envModel != "" {
		view.Model = envModel
		view.ModelSource = "env"
	}
	if envVersion := s.env("AI_API_VERSION"); envVersion != "" {
		view.APIVersion = envVersion
		view.APIVersionSource = "env"
	}
	if envMax := s.env("AI_MAX_OUTPUT_TOKENS"); envMax != "" {
		if n, parseErr := strconv.Atoi(envMax); parseErr == nil && n > 0 {
			view.MaxOutputTokens = n
		}
	}
	if envTemp := s.env("AI_TEMPERATURE"); envTemp != "" {
		if f, parseErr := strconv.ParseFloat(envTemp, 64); parseErr == nil {
			view.Temperature = f
		}
	}
	if envTimeout := s.env("AI_TIMEOUT_SECONDS"); envTimeout != "" {
		if n, parseErr := strconv.Atoi(envTimeout); parseErr == nil && n > 0 {
			view.TimeoutSeconds = n
		}
	}
	if envKey := s.env("AI_API_KEY"); envKey != "" {
		apiKey = envKey
		view.HasAPIKey = true
		view.APIKeyStatus = "env"
		view.APIKeySource = "env"
	} else if row.APIKeyEnc != "" {
		view.HasAPIKey = true
		view.APIKeyStatus = "stored"
		view.APIKeySource = "stored"
		decoded, decodeErr := base64.StdEncoding.DecodeString(row.APIKeyEnc)
		if decodeErr != nil {
			view.UsableReason = "stored AI API key is corrupt; re-enter it"
		} else if s.Cipher == nil || !s.Cipher.Enabled() {
			view.UsableReason = "stored AI API key cannot be decrypted: webhook encryption key is not configured"
		} else if plaintext, decryptErr := s.Cipher.Decrypt(decoded, row.APIKeyKeyVersion); decryptErr != nil {
			view.UsableReason = "stored AI API key cannot be decrypted with the configured webhook keyring"
		} else {
			apiKey = plaintext
		}
	}

	baseURL := view.BaseURL
	if baseURL == "" {
		if view.Provider == "anthropic" {
			baseURL = defaultAnthropicBaseURL
		} else if view.Provider != "" {
			baseURL = defaultOpenAIBaseURL
		}
	}
	cfg := ProviderConfig{
		Provider:        view.Provider,
		BaseURL:         baseURL,
		Model:           view.Model,
		APIKey:          apiKey,
		APIVersion:      view.APIVersion,
		MaxOutputTokens: view.MaxOutputTokens,
		Temperature:     view.Temperature,
		TimeoutSeconds:  view.TimeoutSeconds,
	}
	normalized, warning, cfgErr := NormalizeProviderConfig(cfg)
	view.Warning = warning
	if cfgErr != nil {
		view.Usable = false
		if view.UsableReason == "" {
			view.UsableReason = cfgErr.Error()
		}
	} else if view.UsableReason != "" {
		view.Usable = false
	} else if !view.Enabled {
		view.Usable = false
		view.UsableReason = "AI assistant is disabled"
	} else {
		view.Usable = true
	}
	if view.Warning == "" && normalized.BaseURL != "" {
		if localWarning, localErr := ValidateBaseURL(normalized.BaseURL); localErr == nil {
			view.Warning = localWarning
		}
	}
	resolved := &resolvedSettings{view: view, config: cfg}
	if cfgErr == nil {
		resolved.config = normalized
	}
	return resolved, nil
}

// GetView returns the safe settings view (never includes the API key).
func (s *SettingsService) GetView(ctx context.Context) (*SettingsView, error) {
	resolved, err := s.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return &resolved.view, nil
}

// EffectiveProvider returns the configured provider when the assistant is enabled and
// usable. It returns a user-facing reason otherwise.
func (s *SettingsService) EffectiveProvider(ctx context.Context) (Provider, ProviderConfig, string, error) {
	resolved, err := s.resolve(ctx)
	if err != nil {
		return nil, ProviderConfig{}, "", err
	}
	if !resolved.view.Usable {
		reason := resolved.view.UsableReason
		if reason == "" {
			reason = "AI assistant is not configured"
		}
		return nil, resolved.config, reason, errors.New(reason)
	}
	provider, err := NewProvider(resolved.config)
	if err != nil {
		return nil, resolved.config, resolved.view.Warning, err
	}
	return provider, resolved.config, resolved.view.Warning, nil
}

// TestConnection probes the effective provider without returning any secret.
func (s *SettingsService) TestConnection(ctx context.Context) (TestResult, error) {
	provider, _, warning, err := s.EffectiveProvider(ctx)
	if err != nil {
		return TestResult{}, err
	}
	start := time.Now()
	model, testErr := provider.TestConnection(ctx)
	result := TestResult{Model: model, Latency: time.Since(start), Warning: warning}
	if testErr != nil {
		return result, testErr
	}
	return result, nil
}

// Save persists the super-admin settings. An empty APIKey preserves the stored key unless
// ClearAPIKey is true. The plaintext key is encrypted with the webhook keyring and never
// written or logged in clear.
func (s *SettingsService) Save(ctx context.Context, input SettingsInput, actor string) (*SettingsView, error) {
	row, err := s.Store.Load(ctx)
	if err != nil {
		return nil, err
	}
	if row == nil {
		row = &models.AISettings{ID: models.AISettingsRowID}
	}
	provider := strings.ToLower(strings.TrimSpace(input.Provider))
	if provider != "" && provider != "openai-compatible" && provider != "anthropic" {
		return nil, errors.New("provider must be openai-compatible or anthropic")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL != "" {
		if _, err := ValidateBaseURL(baseURL); err != nil {
			return nil, err
		}
	}
	maxTokens := input.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = 1024
	}
	if maxTokens > 32768 {
		return nil, errors.New("max output tokens must be between 1 and 32768")
	}
	temperature := input.Temperature
	if temperature < 0 || temperature > 2 {
		return nil, errors.New("temperature must be between 0 and 2")
	}
	timeout := input.TimeoutSeconds
	if timeout <= 0 {
		timeout = 60
	}
	if timeout > 600 {
		return nil, errors.New("timeout must be between 1 and 600 seconds")
	}
	if key := strings.TrimSpace(input.APIKey); key != "" {
		if s.Cipher == nil || !s.Cipher.Enabled() {
			return nil, errors.New("AI API key encryption is not configured: set WEBHOOK_SECRET_ENCRYPTION_KEY")
		}
		ciphertext, version, encErr := s.Cipher.Encrypt(key)
		if encErr != nil {
			return nil, errors.New("failed to encrypt AI API key")
		}
		row.APIKeyEnc = base64.StdEncoding.EncodeToString(ciphertext)
		row.APIKeyKeyVersion = version
	} else if input.ClearAPIKey {
		row.APIKeyEnc = ""
		row.APIKeyKeyVersion = 0
	}
	row.Enabled = input.Enabled
	row.Provider = provider
	row.BaseURL = baseURL
	row.Model = strings.TrimSpace(input.Model)
	row.APIVersion = strings.TrimSpace(input.APIVersion)
	row.MaxOutputTokens = maxTokens
	row.Temperature = temperature
	row.TimeoutSeconds = timeout
	row.UpdatedBy = actor
	row.UpdatedAt = time.Now()
	if err := s.Store.Save(ctx, row); err != nil {
		return nil, fmt.Errorf("failed to save AI settings: %w", err)
	}
	return s.GetView(ctx)
}
