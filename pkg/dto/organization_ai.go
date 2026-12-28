package dto

import "time"

// SetOrganizationAISettingsRequest upserts organisation-scoped AI settings. Enabled is
// optional so an API caller can omit it; the handler preserves the stored value or
// defaults to true for a new row. APIKey is write-only.
type SetOrganizationAISettingsRequest struct {
	Enabled                 *bool   `json:"enabled"`
	Mode                    string  `json:"mode"`
	Provider                string  `json:"provider"`
	BaseURL                 string  `json:"base_url"`
	Model                   string  `json:"model"`
	APIVersion              string  `json:"api_version"`
	APIKey                  string  `json:"api_key"`
	ClearAPIKey             bool    `json:"clear_api_key"`
	MaxOutputTokens         int     `json:"max_output_tokens"`
	Temperature             float64 `json:"temperature"`
	TimeoutSeconds          int     `json:"timeout_seconds"`
	DailyTokenBudget        int64   `json:"daily_token_budget"`
	MonthlyTokenBudget      int64   `json:"monthly_token_budget"`
	PerAdminDailyTokenLimit int64   `json:"per_admin_daily_token_limit"`
	WarningThresholdPercent int     `json:"warning_threshold_percent"`
}

// OrganizationAISettingsResponse is the safe, key-free representation of organisation AI
// settings returned by the owner-level admin API.
type OrganizationAISettingsResponse struct {
	OrganizationID          string    `json:"organization_id"`
	Stored                  bool      `json:"stored"`
	Enabled                 bool      `json:"enabled"`
	Mode                    string    `json:"mode"`
	Provider                string    `json:"provider"`
	BaseURL                 string    `json:"base_url"`
	Model                   string    `json:"model"`
	APIVersion              string    `json:"api_version"`
	APIKeyStored            bool      `json:"api_key_stored"`
	MaxOutputTokens         int       `json:"max_output_tokens"`
	Temperature             float64   `json:"temperature"`
	TimeoutSeconds          int       `json:"timeout_seconds"`
	DailyTokenBudget        int64     `json:"daily_token_budget"`
	MonthlyTokenBudget      int64     `json:"monthly_token_budget"`
	PerAdminDailyTokenLimit int64     `json:"per_admin_daily_token_limit"`
	WarningThresholdPercent int       `json:"warning_threshold_percent"`
	UpdatedBy               string    `json:"updated_by"`
	UpdatedAt               time.Time `json:"updated_at,omitempty"`
}

// AIProviderTestResponse is the safe result of an organisation or deployment provider test.
type AIProviderTestResponse struct {
	Success   bool   `json:"success"`
	Model     string `json:"model,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Warning   string `json:"warning,omitempty"`
}
