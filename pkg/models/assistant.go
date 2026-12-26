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
	CreatedAt      time.Time       `gorm:"index" json:"created_at"`
}

// TableName specifies the table name for AssistantMessage.
func (AssistantMessage) TableName() string {
	return "assistant_messages"
}
