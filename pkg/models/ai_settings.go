package models

import "time"

// AISettings is the deployment-wide AI provider configuration (single row id "default").
// APIKeyEnc holds AES-256-GCM ciphertext; the plaintext key is never exposed or logged.
type AISettings struct {
	ID               string    `gorm:"type:varchar(32);primaryKey" json:"id"`
	Enabled          bool      `gorm:"not null;default:false" json:"enabled"`
	Provider         string    `gorm:"type:varchar(32);not null;default:''" json:"provider"`
	BaseURL          string    `gorm:"type:text;not null;default:''" json:"base_url"`
	Model            string    `gorm:"type:varchar(255);not null;default:''" json:"model"`
	APIKeyEnc        string    `gorm:"type:text;not null;default:''" json:"-"`
	APIKeyKeyVersion int16     `gorm:"not null;default:0" json:"-"`
	APIVersion       string    `gorm:"type:varchar(64);not null;default:''" json:"api_version"`
	MaxOutputTokens  int       `gorm:"not null;default:1024" json:"max_output_tokens"`
	Temperature      float64   `gorm:"not null;default:0.2" json:"temperature"`
	TimeoutSeconds   int       `gorm:"not null;default:60" json:"timeout_seconds"`
	UpdatedBy        string    `gorm:"type:varchar(255);not null;default:''" json:"updated_by"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// TableName specifies the table name for AISettings.
func (AISettings) TableName() string {
	return "ai_settings"
}

const (
	AIProviderOpenAICompatible = "openai-compatible"
	AIProviderAnthropic        = "anthropic"
	AISettingsRowID            = "default"
)
