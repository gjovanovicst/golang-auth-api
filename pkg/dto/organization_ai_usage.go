package dto

// AIUsageTotals is a content-free token aggregate.
type AIUsageTotals struct {
	InputTokens     int64 `json:"input_tokens"`
	OutputTokens    int64 `json:"output_tokens"`
	EstimatedTokens int64 `json:"estimated_tokens"`
	TotalTokens     int64 `json:"total_tokens"`
	Messages        int64 `json:"messages"`
}

// AIUsageDaily is one UTC day in an organisation usage report.
type AIUsageDaily struct {
	Day             string `json:"day"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
	Messages        int64  `json:"messages"`
}

// AIUsageAdmin is one admin's usage aggregate (no content or credentials).
type AIUsageAdmin struct {
	AdminID         string `json:"admin_id"`
	AdminUsername   string `json:"admin_username"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
	Messages        int64  `json:"messages"`
}

// AIUsageProvider is one provider/model usage aggregate.
type AIUsageProvider struct {
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	EstimatedTokens int64  `json:"estimated_tokens"`
	TotalTokens     int64  `json:"total_tokens"`
	Messages        int64  `json:"messages"`
}

// AIUsageBudgetStatus is the current UTC daily/monthly budget state.
type AIUsageBudgetStatus struct {
	DailyTokens             int64  `json:"daily_tokens"`
	DailyLimit              int64  `json:"daily_limit"`
	MonthlyTokens           int64  `json:"monthly_tokens"`
	MonthlyLimit            int64  `json:"monthly_limit"`
	PerAdminDailyLimit      int64  `json:"per_admin_daily_limit"`
	WarningThresholdPercent int    `json:"warning_threshold_percent"`
	Warning                 string `json:"warning,omitempty"`
}

// OrganizationAIUsageResponse is the owner-level organisation AI usage report.
type OrganizationAIUsageResponse struct {
	OrganizationID string              `json:"organization_id"`
	From           string              `json:"from"`
	To             string              `json:"to"`
	Totals         AIUsageTotals       `json:"totals"`
	Daily          []AIUsageDaily      `json:"daily"`
	Admins         []AIUsageAdmin      `json:"admins"`
	Providers      []AIUsageProvider   `json:"providers"`
	Budget         AIUsageBudgetStatus `json:"budget"`
}
