package models

import (
	"time"

	"github.com/google/uuid"
)

const (
	// OrganizationAIModeDefault uses the deployment-wide AI provider settings.
	OrganizationAIModeDefault = "default"
	// OrganizationAIModeBYO uses the organisation's own provider/key configuration.
	OrganizationAIModeBYO = "byo"
)

// OrganizationAISettings is the optional per-organisation AI configuration (v2.2).
// It controls whether the assistant is enabled for the organisation, whether it uses the
// deployment default or its own provider, and the organisation's token budgets. The API
// key is write-only AES-256-GCM ciphertext; plaintext keys are never returned or logged.
type OrganizationAISettings struct {
	OrganizationID          uuid.UUID `gorm:"type:uuid;primaryKey" json:"organization_id"`
	Enabled                 bool      `gorm:"not null;default:true" json:"enabled"`
	Mode                    string    `gorm:"type:varchar(20);not null;default:'default'" json:"mode"`
	Provider                string    `gorm:"type:varchar(32);not null;default:''" json:"provider"`
	BaseURL                 string    `gorm:"type:text;not null;default:''" json:"base_url"`
	Model                   string    `gorm:"type:varchar(255);not null;default:''" json:"model"`
	APIKeyEnc               string    `gorm:"type:text;not null;default:''" json:"-"`
	APIKeyKeyVersion        int16     `gorm:"not null;default:0" json:"-"`
	APIVersion              string    `gorm:"type:varchar(64);not null;default:''" json:"api_version"`
	MaxOutputTokens         int       `gorm:"not null;default:1024" json:"max_output_tokens"`
	Temperature             float64   `gorm:"not null;default:0.2" json:"temperature"`
	TimeoutSeconds          int       `gorm:"not null;default:60" json:"timeout_seconds"`
	DailyTokenBudget        int64     `gorm:"not null;default:0" json:"daily_token_budget"`
	MonthlyTokenBudget      int64     `gorm:"not null;default:0" json:"monthly_token_budget"`
	PerAdminDailyTokenLimit int64     `gorm:"not null;default:0" json:"per_admin_daily_token_limit"`
	WarningThresholdPercent int       `gorm:"not null;default:80" json:"warning_threshold_percent"`
	UpdatedBy               string    `gorm:"type:varchar(255);not null;default:''" json:"updated_by"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

// TableName specifies the table name for OrganizationAISettings.
func (OrganizationAISettings) TableName() string {
	return "organization_ai_settings"
}
