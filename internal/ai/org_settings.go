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
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"gorm.io/gorm"
)

const (
	OrganizationAIDefaultMaxOutputTokens = 1024
	OrganizationAIDefaultTemperature     = 0.2
	OrganizationAIDefaultTimeoutSeconds  = 60
	OrganizationAIDefaultWarningPercent  = 80

	OrganizationProviderSourceDeployment   = "deployment"
	OrganizationProviderSourceOrganisation = "organization"
)

// OrganizationProviderStatus is the safe effective-provider state for an organisation.
type OrganizationProviderStatus struct {
	Enabled  bool
	Source   string
	Provider string
	Model    string
	Usable   bool
	Reason   string
	Warning  string
}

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

// OrganizationSettingsService resolves and stores organisation-scoped AI settings. Provider
// resolution follows the v2.2 design: global deployment switch, org enablement, explicit
// deployment fallback, and fail-closed BYO. Budget enforcement is delivered by the next
// v2.2 slice.
type OrganizationSettingsService struct {
	Store      OrganizationSettingsStore
	Cipher     *webhook.Cipher
	Deployment *SettingsService // deployment default and global AI switch
	Env        func(string) string
}

// NewOrganizationSettingsService builds an organisation AI settings service.
func NewOrganizationSettingsService(store OrganizationSettingsStore, cipher *webhook.Cipher, deployment *SettingsService) *OrganizationSettingsService {
	return &OrganizationSettingsService{Store: store, Cipher: cipher, Deployment: deployment}
}

func (s *OrganizationSettingsService) env(key string) string {
	if s.Env != nil {
		return strings.TrimSpace(s.Env(key))
	}
	return strings.TrimSpace(viper.GetString(key))
}

func (s *OrganizationSettingsService) allowOrgProviderConfig() (bool, error) {
	raw := s.env("AI_ALLOW_ORG_PROVIDER_CONFIG")
	if raw == "" {
		return true, nil
	}
	allowed, err := strconv.ParseBool(raw)
	if err != nil {
		return false, errors.New("AI_ALLOW_ORG_PROVIDER_CONFIG is not a valid boolean")
	}
	return allowed, nil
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
	if mode == models.OrganizationAIModeBYO {
		allowed, allowErr := s.allowOrgProviderConfig()
		if allowErr != nil {
			return OrganizationSettingsView{}, orgSettingsInputError("%s", allowErr.Error())
		}
		if !allowed {
			return OrganizationSettingsView{}, orgSettingsInputError("organisation AI provider configuration is disabled by AI_ALLOW_ORG_PROVIDER_CONFIG")
		}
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

type organizationProviderResolution struct {
	source       string
	enabled      bool
	provider     Provider
	config       ProviderConfig
	providerName string
	model        string
	warning      string
	usable       bool
	reason       string
}

// resolve applies the v2.2 provider precedence:
//   - the deployment switch (AI_ENABLED / ai_settings.enabled) is the global kill switch;
//   - an org row with enabled=false disables AI for that organisation;
//   - mode=byo uses only the organisation provider and fails closed;
//   - otherwise the deployment default is used.
func (s *OrganizationSettingsService) resolve(ctx context.Context, organizationID uuid.UUID) (*organizationProviderResolution, error) {
	if s.Deployment == nil {
		return nil, errors.New("AI provider settings are not available")
	}
	deploymentView, err := s.Deployment.GetView(ctx)
	if err != nil {
		return nil, err
	}
	resolution := &organizationProviderResolution{
		source:       OrganizationProviderSourceDeployment,
		enabled:      deploymentView.Enabled,
		providerName: deploymentView.Provider,
		model:        deploymentView.Model,
		warning:      deploymentView.Warning,
	}
	if !deploymentView.Enabled {
		resolution.reason = deploymentView.UsableReason
		if resolution.reason == "" {
			resolution.reason = "AI assistant is disabled"
		}
		return resolution, nil
	}
	row, err := s.Store.Load(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	if row != nil && !row.Enabled {
		resolution.source = OrganizationProviderSourceOrganisation
		resolution.enabled = false
		resolution.providerName = row.Provider
		resolution.model = row.Model
		resolution.reason = "AI assistant is disabled for this organization"
		return resolution, nil
	}
	if row != nil && row.Mode != "" && row.Mode != models.OrganizationAIModeDefault {
		resolution.source = OrganizationProviderSourceOrganisation
		resolution.providerName = row.Provider
		resolution.model = row.Model
		if row.Mode != models.OrganizationAIModeBYO {
			resolution.reason = "unsupported organisation AI mode"
			return resolution, nil
		}
		allowed, allowErr := s.allowOrgProviderConfig()
		if allowErr != nil {
			resolution.reason = allowErr.Error()
			return resolution, nil
		}
		if !allowed {
			resolution.reason = "organisation AI provider configuration is disabled by AI_ALLOW_ORG_PROVIDER_CONFIG"
			return resolution, nil
		}
		provider, cfg, warning, buildErr := s.buildOrganizationProvider(row)
		if buildErr != nil {
			resolution.reason = buildErr.Error()
			return resolution, nil
		}
		resolution.provider = provider
		resolution.config = cfg
		resolution.providerName = cfg.Provider
		resolution.model = cfg.Model
		resolution.warning = warning
		resolution.usable = true
		return resolution, nil
	}
	if !deploymentView.Usable {
		resolution.reason = deploymentView.UsableReason
		if resolution.reason == "" {
			resolution.reason = "AI provider is not configured"
		}
		return resolution, nil
	}
	provider, cfg, warning, providerErr := s.Deployment.EffectiveProvider(ctx)
	if providerErr != nil {
		resolution.reason = providerErr.Error()
		return resolution, nil
	}
	resolution.provider = provider
	resolution.config = cfg
	resolution.providerName = cfg.Provider
	resolution.model = cfg.Model
	resolution.warning = warning
	resolution.usable = true
	return resolution, nil
}

// EffectiveProvider resolves the provider for one organisation, applying BYO/default
// fallback and the global deployment switch.
func (s *OrganizationSettingsService) EffectiveProvider(ctx context.Context, organizationID uuid.UUID) (Provider, ProviderConfig, string, error) {
	resolution, err := s.resolve(ctx, organizationID)
	if err != nil {
		return nil, ProviderConfig{}, "", err
	}
	if !resolution.usable {
		reason := resolution.reason
		if reason == "" {
			reason = "AI assistant is disabled or not configured"
		}
		return nil, resolution.config, resolution.warning, errors.New(reason)
	}
	return resolution.provider, resolution.config, resolution.warning, nil
}

// Status returns the safe effective-provider state for the assistant status endpoint.
func (s *OrganizationSettingsService) Status(ctx context.Context, organizationID uuid.UUID) OrganizationProviderStatus {
	resolution, err := s.resolve(ctx, organizationID)
	if err != nil {
		return OrganizationProviderStatus{Reason: err.Error()}
	}
	return OrganizationProviderStatus{
		Enabled: resolution.enabled, Source: resolution.source,
		Provider: resolution.providerName, Model: resolution.model,
		Usable: resolution.usable, Reason: resolution.reason, Warning: resolution.warning,
	}
}

// TestConnection probes the organisation's effective provider. A global kill or disabled
// organisation makes it unavailable; BYO never falls back. Keys are decrypted only in
// memory and never returned.
func (s *OrganizationSettingsService) TestConnection(ctx context.Context, organizationID uuid.UUID) (TestResult, error) {
	resolution, err := s.resolve(ctx, organizationID)
	if err != nil {
		return TestResult{}, err
	}
	if !resolution.usable {
		reason := resolution.reason
		if reason == "" {
			reason = "AI assistant is disabled or not configured"
		}
		return TestResult{}, errors.New(reason)
	}
	start := time.Now()
	model, testErr := resolution.provider.TestConnection(ctx)
	result := TestResult{Model: model, Latency: time.Since(start), Warning: resolution.warning}
	if testErr != nil {
		return result, testErr
	}
	return result, nil
}

func (s *OrganizationSettingsService) buildOrganizationProvider(row *models.OrganizationAISettings) (Provider, ProviderConfig, string, error) {
	apiKey := ""
	if row.APIKeyEnc != "" {
		decoded, decodeErr := base64.StdEncoding.DecodeString(row.APIKeyEnc)
		if decodeErr != nil {
			return nil, ProviderConfig{}, "", errors.New("stored organisation AI API key is corrupt; re-enter it")
		}
		if s.Cipher == nil || !s.Cipher.Enabled() {
			return nil, ProviderConfig{}, "", errors.New("stored organisation AI API key cannot be decrypted: webhook encryption key is not configured")
		}
		plaintext, decryptErr := s.Cipher.Decrypt(decoded, row.APIKeyKeyVersion)
		if decryptErr != nil {
			return nil, ProviderConfig{}, "", errors.New("stored organisation AI API key cannot be decrypted with the configured webhook keyring")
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
		return nil, ProviderConfig{}, "", err
	}
	provider, err := NewProvider(normalized)
	if err != nil {
		return nil, ProviderConfig{}, "", err
	}
	return provider, normalized, warning, nil
}
