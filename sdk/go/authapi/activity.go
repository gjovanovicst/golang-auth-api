package authapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// ActivityLog is one account-security event. Details is deliberately untyped (object,
// array or null) because the API stores event-specific JSON.
type ActivityLog struct {
	ID             string `json:"id"`
	UserID         string `json:"user_id"`
	OrganizationID string `json:"organization_id,omitempty"`
	EventType      string `json:"event_type"`
	Timestamp      string `json:"timestamp"`
	IPAddress      string `json:"ip_address"`
	UserAgent      string `json:"user_agent"`
	Details        any    `json:"details"`
	IsAnomaly      bool   `json:"is_anomaly"`
	Severity       string `json:"severity"`
}

// Pagination is the page metadata returned by activity-log listings.
type Pagination struct {
	Page         int   `json:"page"`
	Limit        int   `json:"limit"`
	TotalRecords int64 `json:"total_records"`
	TotalPages   int   `json:"total_pages"`
	HasNext      bool  `json:"has_next"`
	HasPrevious  bool  `json:"has_previous"`
}

// ActivityLogPage is the response from GET /activity-logs.
type ActivityLogPage struct {
	Data       []ActivityLog `json:"data"`
	Pagination Pagination    `json:"pagination"`
}

// ActivityLogQuery filters the authenticated user's activity logs.
type ActivityLogQuery struct {
	Page      int
	Limit     int
	EventType string
	StartDate string
	EndDate   string
}

// ActivityLogExportQuery filters the authenticated user's activity-log export.
type ActivityLogExportQuery struct {
	Format    string // "json" (default) or "csv"
	EventType string
	StartDate string
	EndDate   string
}

// ActivityLogExportJSON is the JSON export payload.
type ActivityLogExportJSON struct {
	Data       []ActivityLog `json:"data"`
	Count      int           `json:"count"`
	Truncated  bool          `json:"truncated"`
	ExportedAt string        `json:"exported_at"`
}

// ActivityLogExportResult contains exactly one of JSON or CSV, selected by Format.
type ActivityLogExportResult struct {
	Format      string
	Truncated   bool
	ContentType string
	JSON        *ActivityLogExportJSON
	CSV         string
}

func activityQueryValues(page, limit int, eventType, startDate, endDate string) url.Values {
	values := url.Values{}
	if page > 0 {
		values.Set("page", strconv.Itoa(page))
	}
	if limit > 0 {
		values.Set("limit", strconv.Itoa(limit))
	}
	if eventType != "" {
		values.Set("event_type", eventType)
	}
	if startDate != "" {
		values.Set("start_date", startDate)
	}
	if endDate != "" {
		values.Set("end_date", endDate)
	}
	return values
}

func querySuffix(values url.Values) string {
	if encoded := values.Encode(); encoded != "" {
		return "?" + encoded
	}
	return ""
}

// ActivityLogs lists the authenticated user's activity logs with optional pagination and
// event/date filters.
func (c *Client) ActivityLogs(ctx context.Context, query ActivityLogQuery) (*ActivityLogPage, error) {
	var page ActivityLogPage
	path := "/activity-logs" + querySuffix(activityQueryValues(query.Page, query.Limit, query.EventType, query.StartDate, query.EndDate))
	if err := c.doAuth(ctx, request{method: http.MethodGet, path: path, idempotent: true}, &page); err != nil {
		return nil, err
	}
	return &page, nil
}

// ActivityLog returns one of the authenticated user's activity logs by ID.
func (c *Client) ActivityLog(ctx context.Context, id string) (*ActivityLog, error) {
	if id == "" {
		return nil, errors.New("authapi: activity-log ID is required")
	}
	var log ActivityLog
	if err := c.doAuth(ctx, request{
		method:     http.MethodGet,
		path:       "/activity-logs/" + url.PathEscape(id),
		idempotent: true,
	}, &log); err != nil {
		return nil, err
	}
	return &log, nil
}

// ActivityLogEventTypes returns the event-type values accepted by the activity-log filter.
func (c *Client) ActivityLogEventTypes(ctx context.Context) ([]string, error) {
	var response struct {
		EventTypes []string `json:"event_types"`
	}
	if err := c.doAuth(ctx, request{
		method:     http.MethodGet,
		path:       "/activity-logs/event-types",
		idempotent: true,
	}, &response); err != nil {
		return nil, err
	}
	return response.EventTypes, nil
}

// ExportActivityLogs downloads the authenticated user's activity logs as JSON or CSV.
// For JSON, JSON is populated with the parsed payload; for CSV, CSV contains the raw
// UTF-8 document (including the API's BOM) and Truncated comes from X-Export-Truncated.
func (c *Client) ExportActivityLogs(ctx context.Context, query ActivityLogExportQuery) (*ActivityLogExportResult, error) {
	format := strings.ToLower(strings.TrimSpace(query.Format))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "csv" {
		return nil, errors.New("authapi: activity-log export format must be json or csv")
	}
	values := activityQueryValues(0, 0, query.EventType, query.StartDate, query.EndDate)
	values.Set("format", format)

	var raw []byte
	var headers http.Header
	err := c.doAuth(ctx, request{
		method:     http.MethodGet,
		path:       "/activity-logs/export" + querySuffix(values),
		idempotent: true,
		rawOut:     &raw,
		headersOut: &headers,
	}, nil)
	if err != nil {
		return nil, err
	}

	result := &ActivityLogExportResult{
		Format:      format,
		Truncated:   strings.EqualFold(headers.Get("X-Export-Truncated"), "true"),
		ContentType: headers.Get("Content-Type"),
	}
	if format == "csv" {
		result.CSV = string(raw)
		return result, nil
	}
	var exported ActivityLogExportJSON
	if err := json.Unmarshal(raw, &exported); err != nil {
		return nil, errors.New("authapi: invalid activity-log JSON export")
	}
	result.JSON = &exported
	result.Truncated = result.Truncated || exported.Truncated
	return result, nil
}
