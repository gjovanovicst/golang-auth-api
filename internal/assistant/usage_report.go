package assistant

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// UsageDailyRow is one UTC day in the organisation usage report.
type UsageDailyRow struct {
	Day             string `json:"day"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	Messages        int64  `json:"messages"`
}

// UsageAdminRow is one admin's usage in the organisation report.
type UsageAdminRow struct {
	AdminID         uuid.UUID `json:"admin_id"`
	AdminUsername   string    `json:"admin_username"`
	InputTokens     int64     `json:"input_tokens"`
	OutputTokens    int64     `json:"output_tokens"`
	EstimatedTokens int64     `json:"estimated_tokens"`
	Messages        int64     `json:"messages"`
}

// UsageProviderRow is one provider/model's usage in the organisation report.
type UsageProviderRow struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	Messages        int64  `json:"messages"`
}

// OrganizationUsageReport is a safe, content-free usage aggregate for one organisation.
type OrganizationUsageReport struct {
	OrganizationID string             `json:"organization_id"`
	From           time.Time          `json:"from"`
	To             time.Time          `json:"to"`
	Totals         UsageSummary       `json:"totals"`
	Daily          []UsageDailyRow    `json:"daily"`
	Admins         []UsageAdminRow    `json:"admins"`
	Providers      []UsageProviderRow `json:"providers"`
}

// OrganizationUsageStore is implemented by stores that can aggregate usage across an
// organisation (GormStore in production). The service treats a non-implementing test store
// as zero usage, matching the existing UsageStore fallback.
type OrganizationUsageStore interface {
	OrganizationUsageSince(ctx context.Context, organizationID uuid.UUID, since time.Time) (UsageSummary, error)
}

// OrganizationUsageReportStore is implemented by stores that can return the full usage
// breakdown. It is separate so existing Store fakes remain compatible.
type OrganizationUsageReportStore interface {
	OrganizationUsage(ctx context.Context, organizationID uuid.UUID, from, to time.Time) (OrganizationUsageReport, error)
}

// OrganizationUsageSince returns assistant-turn token totals for the organisation since the
// given instant. Only assistant messages are charged; user messages never carry usage.
func (s *GormStore) OrganizationUsageSince(ctx context.Context, organizationID uuid.UUID, since time.Time) (UsageSummary, error) {
	var summary UsageSummary
	err := s.DB.WithContext(ctx).Table("assistant_messages AS m").
		Joins("JOIN assistant_conversations AS c ON c.id = m.conversation_id").
		Where("c.organization_id = ? AND m.role = 'assistant' AND m.created_at >= ?", organizationID, since).
		Select("COALESCE(SUM(m.input_tokens),0) AS input_tokens, COALESCE(SUM(m.output_tokens),0) AS output_tokens, COALESCE(SUM(CASE WHEN m.usage_source='estimated' THEN m.input_tokens + m.output_tokens ELSE 0 END),0) AS estimated_tokens, COUNT(m.id) AS messages").
		Scan(&summary).Error
	summary.Since = since
	return summary, err
}

// OrganizationUsage returns the bounded organisation usage report grouped by UTC day, admin
// and provider/model. Message content and secrets are never selected.
func (s *GormStore) OrganizationUsage(ctx context.Context, organizationID uuid.UUID, from, to time.Time) (OrganizationUsageReport, error) {
	report := OrganizationUsageReport{
		OrganizationID: organizationID.String(),
		From:           from,
		To:             to,
		Daily:          []UsageDailyRow{},
		Admins:         []UsageAdminRow{},
		Providers:      []UsageProviderRow{},
	}
	err := s.DB.WithContext(ctx).Table("assistant_messages AS m").
		Joins("JOIN assistant_conversations AS c ON c.id = m.conversation_id").
		Where("c.organization_id = ? AND m.role = 'assistant' AND m.created_at >= ? AND m.created_at < ?", organizationID, from, to).
		Select("COALESCE(SUM(m.input_tokens),0) AS input_tokens, COALESCE(SUM(m.output_tokens),0) AS output_tokens, COALESCE(SUM(CASE WHEN m.usage_source='estimated' THEN m.input_tokens + m.output_tokens ELSE 0 END),0) AS estimated_tokens, COUNT(m.id) AS messages").
		Scan(&report.Totals).Error
	if err != nil {
		return report, err
	}
	report.Totals.Since = from

	dailyQuery := s.DB.WithContext(ctx).Table("assistant_messages AS m").
		Joins("JOIN assistant_conversations AS c ON c.id = m.conversation_id").
		Where("c.organization_id = ? AND m.role = 'assistant' AND m.created_at >= ? AND m.created_at < ?", organizationID, from, to).
		Select("to_char(m.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD') AS day, COALESCE(SUM(m.input_tokens),0) AS input_tokens, COALESCE(SUM(m.output_tokens),0) AS output_tokens, COALESCE(SUM(CASE WHEN m.usage_source='estimated' THEN m.input_tokens + m.output_tokens ELSE 0 END),0) AS estimated_tokens, COUNT(m.id) AS messages").
		Group("day").Order("day ASC")
	if err := dailyQuery.Scan(&report.Daily).Error; err != nil {
		return report, err
	}

	adminQuery := s.DB.WithContext(ctx).Table("assistant_messages AS m").
		Joins("JOIN assistant_conversations AS c ON c.id = m.conversation_id").
		Joins("LEFT JOIN admin_accounts AS aa ON aa.id = c.admin_id").
		Where("c.organization_id = ? AND m.role = 'assistant' AND m.created_at >= ? AND m.created_at < ?", organizationID, from, to).
		Select("c.admin_id AS admin_id, COALESCE(aa.username,'') AS admin_username, COALESCE(SUM(m.input_tokens),0) AS input_tokens, COALESCE(SUM(m.output_tokens),0) AS output_tokens, COALESCE(SUM(CASE WHEN m.usage_source='estimated' THEN m.input_tokens + m.output_tokens ELSE 0 END),0) AS estimated_tokens, COUNT(m.id) AS messages").
		Group("c.admin_id, aa.username").Order("c.admin_id ASC")
	if err := adminQuery.Scan(&report.Admins).Error; err != nil {
		return report, err
	}

	providerQuery := s.DB.WithContext(ctx).Table("assistant_messages AS m").
		Joins("JOIN assistant_conversations AS c ON c.id = m.conversation_id").
		Where("c.organization_id = ? AND m.role = 'assistant' AND m.created_at >= ? AND m.created_at < ?", organizationID, from, to).
		Select("CASE WHEN m.provider = '' THEN 'legacy' ELSE m.provider END AS provider, CASE WHEN m.model = '' THEN 'legacy' ELSE m.model END AS model, COALESCE(SUM(m.input_tokens),0) AS input_tokens, COALESCE(SUM(m.output_tokens),0) AS output_tokens, COALESCE(SUM(CASE WHEN m.usage_source='estimated' THEN m.input_tokens + m.output_tokens ELSE 0 END),0) AS estimated_tokens, COUNT(m.id) AS messages").
		Group("CASE WHEN m.provider = '' THEN 'legacy' ELSE m.provider END, CASE WHEN m.model = '' THEN 'legacy' ELSE m.model END").
		Order("provider ASC, model ASC")
	if err := providerQuery.Scan(&report.Providers).Error; err != nil {
		return report, err
	}
	return report, nil
}
