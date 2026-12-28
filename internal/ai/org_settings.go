package ai

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	OrganizationAIDefaultMaxOutputTokens = 1024
	OrganizationAIDefaultTemperature     = 0.2
	OrganizationAIDefaultTimeoutSeconds  = 60
	OrganizationAIDefaultWarningPercent  = 80
)

// OrganizationSettingsStore persists an organisation's optional AI configuration.
type OrganizationSettingsStore interface {
	Load(ctx context.Context, organizationID uuid.UUID) (*models.OrganizationAISettings, error)
	Save(ctx context.Context, settings *models.OrganizationAISettings) error
}

// GormOrganizationSettingsStore is the production store backed by organization_ai_settings.
type GormOrganizationSettingsStore struct {
	DB *gorm.DB
}

func (s *GormOrganizationSettingsStore) Load(ctx context.Context, organizationID uuid.UUID) (*models.OrganizationAISettings, error) {
	var row models.OrganizationAISettings
	err := s.DB.WithContext(ctx).Where("organization_id = ?", organizationID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *GormOrganizationSettingsStore) Save(ctx context.Context, settings *models.OrganizationAISettings) error {
	return s.DB.WithContext(ctx).Save(settings).Error
}

// OrganizationSettingsInput is the owner-facing organisation AI configuration input.
// APIKey is write-only; an empty value preserves the stored key unless ClearAPIKey is set.
type OrganizationSettingsInput struct {
	Enabled                 bool
	Mode                    string
	Provider                string
	BaseURL                 string
	Model                   string
	APIVersion              string
	APIKey                  string
	ClearAPIKey             bool
	MaxOutputTokens         int
	Temperature             float64
	TimeoutSeconds          int
	DailyTokenBudget        int64
	MonthlyTokenBudget      int64
	PerAdminDailyTokenLimit int64
	WarningThresholdPercent int
}

// OrganizationSettingsView is the safe, key-free representation of organisation settings.
type OrganizationSettingsView struct {
	OrganizationID          uuid.UUID
	Stored                  bool
	Enabled                 bool
	Mode                    string
	Provider                string
	BaseURL                 string
	Model                   string
	APIVersion              string
	HasAPIKey               bool
	MaxOutputTokens         int
	Temperature             float64
	TimeoutSeconds          int
	DailyTokenBudget        int64
	MonthlyTokenBudget      int64
	PerAdminDailyTokenLimit int64
	WarningThresholdPercent int
	UpdatedBy               string
	UpdatedAt               time.Time
}

// OrganizationSettingsInputError marks validation/configuration errors that are safe to
// expose to an admin API/GUI caller.
type OrganizationSettingsInputError struct {
	Message string
}

func (e *OrganizationSettingsInputError) Error() string { return e.Message }

func orgSettingsInputError(format string, args ...interface{}) error {
	return &OrganizationSettingsInputError{Message: fmt.Sprintf(format, args...)}
}

// OrganizationSettingsService stores and tests organisation-scoped AI settings. Provider
// resolution for assistant turns and budget enforcement are integrated by the follow-up
// v2.2 issues; this service provides the safe settings and provider test foundation.
type OrganizationSettingsService struct {
	Store      OrganizationSettingsStore
	Cipher     *webhook.Cipher
	Deployment *SettingsService // deployment default, used by default-mode test
}

// NewOrganizationSettingsService builds an organisation AI settings service.
func NewOrganizationSettingsService(store OrganizationSettingsStore, cipher *webhook.Cipher, deployment *SettingsService) *OrganizationSettingsService {
	return &OrganizationSettingsService{Store: store, Cipher: cipher, Deployment: deployment}
}

func defaultOrganizationSettingsView(organizationID uuid.UUID) OrganizationSettingsView {
	return OrganizationSettingsView{
		OrganizationID:          organizationID,
		Stored:                  false,
		Enabled:                 true,
		Mode:                    models.OrganizationAIModeDefault,
		MaxOutputTokens:         OrganizationAIDefaultMaxOutputTokens,
		Temperature:             OrganizationAIDefaultTemperature,
		TimeoutSeconds:          OrganizationAIDefaultTimeoutSeconds,
		WarningThresholdPercent: OrganizationAIDefaultWarningPercent,
	}
}

func organizationSettingsView(row *models.OrganizationAISettings) OrganizationSettingsView {
	if row == nil {
		return OrganizationSettingsView{}
	}
	view := OrganizationSettingsView{
		OrganizationID:          row.OrganizationID,
		Stored:                  true,
		Enabled:                 row.Enabled,
		Mode:                    row.Mode,
		Provider:                row.Provider,
		BaseURL:                 row.BaseURL,
		Model:                   row.Model,
		APIVersion:              row.APIVersion,
		HasAPIKey:               row.APIKeyEnc != "",
		MaxOutputTokens:         row.MaxOutputTokens,
		Temperature:             row.Temperature,
		TimeoutSeconds:          row.TimeoutSeconds,
		DailyTokenBudget:        row.DailyTokenBudget,
		MonthlyTokenBudget:      row.MonthlyTokenBudget,
		PerAdminDailyTokenLimit: row.PerAdminDailyTokenLimit,
		WarningThresholdPercent: row.WarningThresholdPercent,
		UpdatedBy:               row.UpdatedBy,
		UpdatedAt:               row.UpdatedAt,
	}
	if view.Mode == "" {
		view.Mode = models.OrganizationAIModeDefault
	}
	if view.MaxOutputTokens <= 0 {
		view.MaxOutputTokens = OrganizationAIDefaultMaxOutputTokens
	}
	if view.TimeoutSeconds <= 0 {
		view.TimeoutSeconds = OrganizationAIDefaultTimeoutSeconds
	}
	if view.WarningThresholdPercent <= 0 {
		view.WarningThresholdPercent = OrganizationAIDefaultWarningPercent
	}
	return view
}

// GetView returns the safe organisation settings. An organisation without a row gets the
// default (enabled, deployment-default, no budgets) view without writing a row.
func (s *OrganizationSettingsService) GetView(ctx context.Context, organizationID uuid.UUID) (OrganizationSettingsView, error) {
	row, err := s.Store.Load(ctx, organizationID)
	if err != nil {
		return OrganizationSettingsView{}, err
	}
	if row == nil {
		return defaultOrganizationSettingsView(organizationID), nil
	}
	return organizationSettingsView(row), nil
}

// Save upserts organisation settings. An empty APIKey keeps the stored ciphertext unless
// ClearAPIKey is set. The plaintext key is encrypted under the versioned keyring and is
// never returned or logged.
func (s *OrganizationSettingsService) Save(ctx context.Context, organizationID uuid.UUID, input OrganizationSettingsInput, actor string) (OrganizationSettingsView, error) {
	row, err := s.Store.Load(ctx, organizationID)
	if err != nil {
		return OrganizationSettingsView{}, err
	}
	if row == nil {
		row = &models.OrganizationAISettings{
			OrganizationID:          organizationID,
			Mode:                    models.OrganizationAIModeDefault,
			MaxOutputTokens:         OrganizationAIDefaultMaxOutputTokens,
			Temperature:             OrganizationAIDefaultTemperature,
			TimeoutSeconds:          OrganizationAIDefaultTimeoutSeconds,
			WarningThresholdPercent: OrganizationAIDefaultWarningPercent,
		}
	}
	mode := strings.ToLower(strings.TrimSpace(input.Mode))
	if mode == "" {
		mode = models.OrganizationAIModeDefault
	}
	if mode != models.OrganizationAIModeDefault && mode != models.OrganizationAIModeBYO {
		return OrganizationSettingsView{}, orgSettingsInputError("mode must be default or byo")
	}
	provider := strings.ToLower(strings.TrimSpace(input.Provider))
	if provider != "" && provider != "openai-compatible" && provider != "anthropic" {
		return OrganizationSettingsView{}, orgSettingsInputError("provider must be openai-compatible or anthropic")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	if baseURL != "" {
		if _, err := ValidateBaseURL(baseURL); err != nil {
			return OrganizationSettingsView{}, &OrganizationSettingsInputError{Message: err.Error()}
		}
	}
	maxTokens := input.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = OrganizationAIDefaultMaxOutputTokens
	}
	if maxTokens > 32768 {
		return OrganizationSettingsView{}, orgSettingsInputError("max output tokens must be between 1 and 32768")
	}
	if input.Temperature < 0 || input.Temperature > 2 {
		return OrganizationSettingsView{}, orgSettingsInputError("temperature must be between 0 and 2")
	}
	timeout := input.TimeoutSeconds
	if timeout <= 0 {
		timeout = OrganizationAIDefaultTimeoutSeconds
	}
	if timeout > 600 {
		return OrganizationSettingsView{}, orgSettingsInputError("timeout must be between 1 and 600 seconds")
	}
	if input.DailyTokenBudget < 0 || input.MonthlyTokenBudget < 0 || input.PerAdminDailyTokenLimit < 0 {
		return OrganizationSettingsView{}, orgSettingsInputError("token budgets must not be negative")
	}
	warning := input.WarningThresholdPercent
	if warning <= 0 {
		warning = OrganizationAIDefaultWarningPercent
	}
	if warning > 100 {
		return OrganizationSettingsView{}, orgSettingsInputError("warning threshold must be between 1 and 100")
	}
	if key := strings.TrimSpace(input.APIKey); key != "" {
		if s.Cipher == nil || !s.Cipher.Enabled() {
			return OrganizationSettingsView{}, errors.New("AI API key encryption is not configured: set WEBHOOK_SECRET_ENCRYPTION_KEY")
		}
		ciphertext, version, encErr := s.Cipher.Encrypt(key)
		if encErr != nil {
			return OrganizationSettingsView{}, errors.New("failed to encrypt AI API key")
		}
		row.APIKeyEnc = base64.StdEncoding.EncodeToString(ciphertext)
		row.APIKeyKeyVersion = version
	} else if input.ClearAPIKey {
		row.APIKeyEnc = ""
		row.APIKeyKeyVersion = 0
	}
	row.Enabled = input.Enabled
	row.Mode = mode
	row.Provider = provider
	row.BaseURL = baseURL
	row.Model = strings.TrimSpace(input.Model)
	row.APIVersion = strings.TrimSpace(input.APIVersion)
	row.MaxOutputTokens = maxTokens
	row.Temperature = input.Temperature
	row.TimeoutSeconds = timeout
	row.DailyTokenBudget = input.DailyTokenBudget
	row.MonthlyTokenBudget = input.MonthlyTokenBudget
	row.PerAdminDailyTokenLimit = input.PerAdminDailyTokenLimit
	row.WarningThresholdPercent = warning
	row.UpdatedBy = actor
	row.UpdatedAt = time.Now()
	if err := s.Store.Save(ctx, row); err != nil {
		return OrganizationSettingsView{}, fmt.Errorf("failed to save organisation AI settings: %w", err)
	}
	return organizationSettingsView(row), nil
}

// TestConnection probes the organisation's effective provider for this settings slice:
// an enabled BYO row uses its own provider and never falls back; otherwise the deployment
// default is tested. Provider keys are decrypted only in memory and never returned.
func (s *OrganizationSettingsService) TestConnection(ctx context.Context, organizationID uuid.UUID) (TestResult, error) {
	row, err := s.Store.Load(ctx, organizationID)
	if err != nil {
		return TestResult{}, err
	}
	if row != nil {
		if !row.Enabled {
			return TestResult{}, errors.New("AI assistant is disabled for this organization")
		}
		if row.Mode == models.OrganizationAIModeBYO {
			return s.testOrganizationProvider(ctx, row)
		}
	}
	if s.Deployment == nil {
		return TestResult{}, errors.New("AI provider settings are not available")
	}
	return s.Deployment.TestConnection(ctx)
}

func (s *OrganizationSettingsService) testOrganizationProvider(ctx context.Context, row *models.OrganizationAISettings) (TestResult, error) {
	apiKey := ""
	if row.APIKeyEnc != "" {
		decoded, decodeErr := base64.StdEncoding.DecodeString(row.APIKeyEnc)
		if decodeErr != nil {
			return TestResult{}, errors.New("stored organisation AI API key is corrupt; re-enter it")
		}
		if s.Cipher == nil || !s.Cipher.Enabled() {
			return TestResult{}, errors.New("stored organisation AI API key cannot be decrypted: webhook encryption key is not configured")
		}
		plaintext, decryptErr := s.Cipher.Decrypt(decoded, row.APIKeyKeyVersion)
		if decryptErr != nil {
			return TestResult{}, errors.New("stored organisation AI API key cannot be decrypted with the configured webhook keyring")
		}
		apiKey = plaintext
	}
	cfg := ProviderConfig{
		Provider: row.Provider, BaseURL: row.BaseURL, Model: row.Model,
		APIKey: apiKey, APIVersion: row.APIVersion,
		MaxOutputTokens: row.MaxOutputTokens, Temperature: row.Temperature, TimeoutSeconds: row.TimeoutSeconds,
	}
	normalized, warning, err := NormalizeProviderConfig(cfg)
	if err != nil {
		return TestResult{}, err
	}
	provider, err := NewProvider(normalized)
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
