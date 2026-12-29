package assistant

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/google/uuid"
)

// budgetSettings are the effective organisation budget controls loaded from the org AI
// settings row. A zero limit means unlimited.
type budgetSettings struct {
	dailyBudget             int64
	monthlyBudget           int64
	perAdminDailyLimit      int64
	warningThresholdPercent int
}

// OrganizationBudgetStatus is the safe current budget state for one organisation.
type OrganizationBudgetStatus struct {
	DailyTokens             int64  `json:"daily_tokens"`
	DailyLimit              int64  `json:"daily_limit"`
	MonthlyTokens           int64  `json:"monthly_tokens"`
	MonthlyLimit            int64  `json:"monthly_limit"`
	PerAdminDailyLimit      int64  `json:"per_admin_daily_limit"`
	WarningThresholdPercent int    `json:"warning_threshold_percent"`
	Warning                 string `json:"warning,omitempty"`
}

func (s *Service) budgetSettings(ctx context.Context, organizationID uuid.UUID) (budgetSettings, error) {
	if s.OrgSettings == nil {
		return budgetSettings{warningThresholdPercent: ai.OrganizationAIDefaultWarningPercent}, nil
	}
	view, err := s.OrgSettings.GetView(ctx, organizationID)
	if err != nil {
		return budgetSettings{}, err
	}
	return budgetSettings{
		dailyBudget:             view.DailyTokenBudget,
		monthlyBudget:           view.MonthlyTokenBudget,
		perAdminDailyLimit:      view.PerAdminDailyTokenLimit,
		warningThresholdPercent: view.WarningThresholdPercent,
	}, nil
}

func effectivePerAdminDailyLimit(deploymentLimit int, orgLimit int64) int64 {
	limit := int64(deploymentLimit)
	if orgLimit > 0 && (limit <= 0 || orgLimit < limit) {
		limit = orgLimit
	}
	if limit < 0 {
		return 0
	}
	return limit
}

func usageTokens(summary UsageSummary) int64 {
	return summary.InputTokens + summary.OutputTokens
}

func budgetWarning(dailyTokens, dailyLimit, monthlyTokens, monthlyLimit int64, threshold int) string {
	if threshold <= 0 {
		threshold = ai.OrganizationAIDefaultWarningPercent
	}
	bestPercent := 0
	label := ""
	if dailyLimit > 0 {
		percent := int(dailyTokens * 100 / dailyLimit)
		if percent >= threshold && percent > bestPercent {
			bestPercent = percent
			label = "daily"
		}
	}
	if monthlyLimit > 0 {
		percent := int(monthlyTokens * 100 / monthlyLimit)
		if percent >= threshold && percent > bestPercent {
			bestPercent = percent
			label = "monthly"
		}
	}
	if label == "" {
		return ""
	}
	return fmt.Sprintf("AI budget warning: %d%% of %s organisation token budget used", bestPercent, label)
}

func (s *Service) organizationUsageSince(ctx context.Context, organizationID uuid.UUID, since time.Time) (UsageSummary, error) {
	store, ok := s.Store.(OrganizationUsageStore)
	if !ok {
		return UsageSummary{Since: since}, nil
	}
	return store.OrganizationUsageSince(ctx, organizationID, since)
}

// OrganizationUsage returns the safe organisation usage report for [from, to). It uses the
// store report implementation when available and falls back to an empty report for fakes.
func (s *Service) OrganizationUsage(ctx context.Context, organizationID uuid.UUID, from, to time.Time) (OrganizationUsageReport, error) {
	if !from.Before(to) {
		return OrganizationUsageReport{}, errors.New("usage period must have from before to")
	}
	store, ok := s.Store.(OrganizationUsageReportStore)
	if !ok {
		return OrganizationUsageReport{
			OrganizationID: organizationID.String(), From: from, To: to,
			Daily: []UsageDailyRow{}, Admins: []UsageAdminRow{}, Providers: []UsageProviderRow{},
		}, nil
	}
	report, err := store.OrganizationUsage(ctx, organizationID, from, to)
	if err != nil {
		return OrganizationUsageReport{}, err
	}
	report.OrganizationID = organizationID.String()
	report.From = from
	report.To = to
	return report, nil
}

// OrganizationBudgetStatus returns current UTC daily/monthly organisation usage and the
// effective limits/warning. It never returns message content or secrets.
func (s *Service) OrganizationBudgetStatus(ctx context.Context, organizationID uuid.UUID) (OrganizationBudgetStatus, error) {
	settings, err := s.budgetSettings(ctx, organizationID)
	if err != nil {
		return OrganizationBudgetStatus{}, err
	}
	now := s.now().UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	orgDaily, err := s.organizationUsageSince(ctx, organizationID, dayStart)
	if err != nil {
		return OrganizationBudgetStatus{}, err
	}
	orgMonthly, err := s.organizationUsageSince(ctx, organizationID, monthStart)
	if err != nil {
		return OrganizationBudgetStatus{}, err
	}
	dailyTokens := usageTokens(orgDaily)
	monthlyTokens := usageTokens(orgMonthly)
	return OrganizationBudgetStatus{
		DailyTokens:             dailyTokens,
		DailyLimit:              settings.dailyBudget,
		MonthlyTokens:           monthlyTokens,
		MonthlyLimit:            settings.monthlyBudget,
		PerAdminDailyLimit:      effectivePerAdminDailyLimit(s.DailyTokenLimit, settings.perAdminDailyLimit),
		WarningThresholdPercent: settings.warningThresholdPercent,
		Warning:                 budgetWarning(dailyTokens, settings.dailyBudget, monthlyTokens, settings.monthlyBudget, settings.warningThresholdPercent),
	}, nil
}

// checkTokenBudgets enforces the organisation and per-admin caps before a provider call. It
// returns a display-only warning when usage reaches the configured threshold. The check is
// performed before each provider step by the assistant loop; an in-flight call may still
// finish and push usage over the cap before its provider-reported usage is persisted.
func (s *Service) checkTokenBudgets(ctx context.Context, adminID, organizationID uuid.UUID) (string, error) {
	status, err := s.OrganizationBudgetStatus(ctx, organizationID)
	if err != nil {
		return "", errors.New("AI budget check failed")
	}
	if status.PerAdminDailyLimit > 0 {
		adminDaily, usageErr := s.usageSince(ctx, adminID, organizationID, startOfUTCDay(s.now()))
		if usageErr != nil {
			return "", errors.New("AI budget check failed")
		}
		if usageTokens(adminDaily) >= status.PerAdminDailyLimit {
			return "", fmt.Errorf("Assistant daily token limit reached (%d tokens); try again tomorrow", status.PerAdminDailyLimit)
		}
	}
	if status.DailyLimit > 0 && status.DailyTokens >= status.DailyLimit {
		return "", fmt.Errorf("Organisation daily AI token budget reached (%d tokens); try again tomorrow", status.DailyLimit)
	}
	if status.MonthlyLimit > 0 && status.MonthlyTokens >= status.MonthlyLimit {
		return "", fmt.Errorf("Organisation monthly AI token budget reached (%d tokens); try again next month", status.MonthlyLimit)
	}
	return status.Warning, nil
}

func startOfUTCDay(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}
