package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AssistantConversation is an admin-scoped AI chat thread bound to one organisation.
type AssistantConversation struct {
	ID             uuid.UUID `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	AdminID        uuid.UUID `gorm:"type:uuid;not null;index" json:"admin_id"`
	OrganizationID uuid.UUID `gorm:"type:uuid;not null;index" json:"organization_id"`
	Title          string    `gorm:"type:varchar(200);not null;default:'New chat'" json:"title"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `gorm:"index" json:"updated_at"`
}

// TableName specifies the table name for AssistantConversation.
func (AssistantConversation) TableName() string {
	return "assistant_conversations"
}

// AssistantMessage stores one persisted chat turn. Tool calls/results are stored as JSON
// arrays for history reconstruction; tool result secrets are never sent to the browser.
type AssistantMessage struct {
	ID             uuid.UUID       `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	ConversationID uuid.UUID       `gorm:"type:uuid;not null;index" json:"conversation_id"`
	Role           string          `gorm:"type:varchar(20);not null" json:"role"` // user, assistant
	Content        string          `gorm:"type:text;not null;default:''" json:"content"`
	ToolCalls      json.RawMessage `gorm:"type:jsonb" json:"tool_calls,omitempty"`
	ToolResults    json.RawMessage `gorm:"type:jsonb" json:"tool_results,omitempty"`
	InputTokens    int             `gorm:"not null;default:0" json:"input_tokens"`
	OutputTokens   int             `gorm:"not null;default:0" json:"output_tokens"`
	Provider       string          `gorm:"type:varchar(32);not null;default:''" json:"provider,omitempty"`
	Model          string          `gorm:"type:varchar(255);not null;default:''" json:"model,omitempty"`
	UsageSource    string          `gorm:"type:varchar(16);not null;default:'none'" json:"usage_source,omitempty"`
	CreatedAt      time.Time       `gorm:"index" json:"created_at"`
}

// TableName specifies the table name for AssistantMessage.
func (AssistantMessage) TableName() string {
	return "assistant_messages"
}

// AssistantAction is a pending or completed write action proposed by the assistant. It is
// bound to one admin, organisation, session and conversation; the stored arguments are
// canonical JSON (never secret fields) and the execution is one-time.
type AssistantAction struct {
	ID                        uuid.UUID       `gorm:"type:uuid;default:gen_random_uuid();primaryKey" json:"id"`
	ConversationID            uuid.UUID       `gorm:"type:uuid;not null;index" json:"conversation_id"`
	AdminID                   uuid.UUID       `gorm:"type:uuid;not null;index" json:"admin_id"`
	OrganizationID            uuid.UUID       `gorm:"type:uuid;not null;index" json:"organization_id"`
	SessionID                 string          `gorm:"type:varchar(128);not null" json:"-"`
	ToolName                  string          `gorm:"type:varchar(100);not null" json:"tool"`
	Args                      json.RawMessage `gorm:"type:jsonb;not null" json:"args,omitempty"`
	ArgsHash                  string          `gorm:"type:varchar(64);not null" json:"args_hash"`
	Summary                   string          `gorm:"type:text;not null" json:"summary"`
	Target                    string          `gorm:"type:text;not null" json:"target"`
	AppID                     *uuid.UUID      `gorm:"type:uuid;index" json:"app_id,omitempty"`
	RequiresTypedConfirmation bool            `gorm:"not null;default:false" json:"requires_typed_confirmation"`
	ConfirmationWord          string          `gorm:"type:varchar(40);not null;default:''" json:"confirmation_word,omitempty"`
	Status                    string          `gorm:"type:varchar(20);not null;index;default:'pending'" json:"status"`
	Result                    string          `gorm:"type:text" json:"result,omitempty"`
	Error                     string          `gorm:"type:text" json:"error,omitempty"`
	ExpiresAt                 time.Time       `gorm:"index" json:"expires_at"`
	ConfirmedAt               *time.Time      `json:"confirmed_at,omitempty"`
	CompletedAt               *time.Time      `json:"completed_at,omitempty"`
	CreatedAt                 time.Time       `json:"created_at"`
	UpdatedAt                 time.Time       `json:"updated_at"`
}

// TableName specifies the table name for AssistantAction.
func (AssistantAction) TableName() string {
	return "assistant_actions"
}
