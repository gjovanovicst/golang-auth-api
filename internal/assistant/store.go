package assistant

import (
	"context"
	"errors"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Store persists admin-scoped assistant conversations and messages.
type Store interface {
	CreateConversation(ctx context.Context, conversation *models.AssistantConversation) error
	GetConversation(ctx context.Context, id, adminID, organizationID uuid.UUID) (*models.AssistantConversation, error)
	ListConversations(ctx context.Context, adminID, organizationID uuid.UUID, limit int) ([]models.AssistantConversation, error)
	DeleteConversation(ctx context.Context, id, adminID, organizationID uuid.UUID) (bool, error)
	UpdateConversationTitle(ctx context.Context, id uuid.UUID, title string) error
	TouchConversation(ctx context.Context, id uuid.UUID) error
	AddMessage(ctx context.Context, message *models.AssistantMessage) error
	ListMessages(ctx context.Context, conversationID uuid.UUID) ([]models.AssistantMessage, error)
	DeleteExpired(ctx context.Context, before time.Time) (int64, error)
}

// GormStore is the production Store.
type GormStore struct {
	DB *gorm.DB
}

func NewGormStore(db *gorm.DB) *GormStore {
	return &GormStore{DB: db}
}

func (s *GormStore) CreateConversation(ctx context.Context, conversation *models.AssistantConversation) error {
	return s.DB.WithContext(ctx).Create(conversation).Error
}

func (s *GormStore) GetConversation(ctx context.Context, id, adminID, organizationID uuid.UUID) (*models.AssistantConversation, error) {
	var conversation models.AssistantConversation
	err := s.DB.WithContext(ctx).
		Where("id = ? AND admin_id = ? AND organization_id = ?", id, adminID, organizationID).
		First(&conversation).Error
	if err != nil {
		return nil, err
	}
	return &conversation, nil
}

func (s *GormStore) ListConversations(ctx context.Context, adminID, organizationID uuid.UUID, limit int) ([]models.AssistantConversation, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var conversations []models.AssistantConversation
	err := s.DB.WithContext(ctx).
		Where("admin_id = ? AND organization_id = ?", adminID, organizationID).
		Order("updated_at DESC").Limit(limit).Find(&conversations).Error
	return conversations, err
}

func (s *GormStore) DeleteConversation(ctx context.Context, id, adminID, organizationID uuid.UUID) (bool, error) {
	removed := false
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&models.AssistantConversation{}).
			Where("id = ? AND admin_id = ? AND organization_id = ?", id, adminID, organizationID).
			Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		if err := tx.Where("conversation_id = ?", id).Delete(&models.AssistantMessage{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ? AND admin_id = ? AND organization_id = ?", id, adminID, organizationID).
			Delete(&models.AssistantConversation{})
		if res.Error != nil {
			return res.Error
		}
		removed = res.RowsAffected > 0
		return nil
	})
	return removed, err
}

func (s *GormStore) UpdateConversationTitle(ctx context.Context, id uuid.UUID, title string) error {
	return s.DB.WithContext(ctx).Model(&models.AssistantConversation{}).
		Where("id = ?", id).Updates(map[string]interface{}{"title": title, "updated_at": time.Now()}).Error
}

func (s *GormStore) TouchConversation(ctx context.Context, id uuid.UUID) error {
	return s.DB.WithContext(ctx).Model(&models.AssistantConversation{}).
		Where("id = ?", id).Update("updated_at", time.Now()).Error
}

func (s *GormStore) AddMessage(ctx context.Context, message *models.AssistantMessage) error {
	return s.DB.WithContext(ctx).Create(message).Error
}

func (s *GormStore) ListMessages(ctx context.Context, conversationID uuid.UUID) ([]models.AssistantMessage, error) {
	var messages []models.AssistantMessage
	err := s.DB.WithContext(ctx).
		Where("conversation_id = ?", conversationID).
		Order("created_at ASC, id ASC").Find(&messages).Error
	return messages, err
}

func (s *GormStore) DeleteExpired(ctx context.Context, before time.Time) (int64, error) {
	var removed int64
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ids []uuid.UUID
		if err := tx.Model(&models.AssistantConversation{}).
			Where("updated_at < ?", before).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := tx.Where("conversation_id IN ?", ids).Delete(&models.AssistantMessage{}).Error; err != nil {
			return err
		}
		res := tx.Where("id IN ?", ids).Delete(&models.AssistantConversation{})
		if res.Error != nil {
			return res.Error
		}
		removed = res.RowsAffected
		return nil
	})
	return removed, err
}

// UsageSummary is aggregated assistant token usage for one admin in one organisation.
type UsageSummary struct {
	InputTokens     int64     `json:"input_tokens"`
	OutputTokens    int64     `json:"output_tokens"`
	EstimatedTokens int64     `json:"estimated_tokens"`
	Messages        int64     `json:"messages"`
	Since           time.Time `json:"since"`
}

// UsageStore is implemented by stores that can aggregate token usage (GormStore in
// production). Service.Usage falls back to zero when a test store does not implement it.
type UsageStore interface {
	UsageSince(ctx context.Context, adminID, organizationID uuid.UUID, since time.Time) (UsageSummary, error)
}

// UsageSince returns token totals for messages in the admin's conversations in the
// organisation at or after since. It never returns message content.
func (s *GormStore) UsageSince(ctx context.Context, adminID, organizationID uuid.UUID, since time.Time) (UsageSummary, error) {
	var summary UsageSummary
	err := s.DB.WithContext(ctx).Model(&models.AssistantMessage{}).
		Joins("JOIN assistant_conversations ON assistant_conversations.id = assistant_messages.conversation_id").
		Where("assistant_conversations.admin_id = ? AND assistant_conversations.organization_id = ? AND assistant_messages.created_at >= ?", adminID, organizationID, since).
		Select("COALESCE(SUM(assistant_messages.input_tokens),0) AS input_tokens, COALESCE(SUM(assistant_messages.output_tokens),0) AS output_tokens, COALESCE(SUM(CASE WHEN assistant_messages.usage_source='estimated' THEN assistant_messages.input_tokens + assistant_messages.output_tokens ELSE 0 END),0) AS estimated_tokens, COUNT(assistant_messages.id) AS messages").
		Scan(&summary).Error
	summary.Since = since
	return summary, err
}

// IsNotFound reports whether err is a GORM not-found error.
func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}
