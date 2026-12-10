package webhook

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Delivery status buckets exposed by the API and the admin GUI.
// They are mutually exclusive: every attempt is exactly one of them.
const (
	// DeliveryStatusSuccess matches attempts the endpoint answered with 2xx.
	DeliveryStatusSuccess = "success"
	// DeliveryStatusFailed matches attempts that will not run again: either the
	// attempt budget is spent (dead letter) or no retry was ever scheduled.
	DeliveryStatusFailed = "failed"
	// DeliveryStatusPending matches failed attempts that still have a retry ahead.
	DeliveryStatusPending = "pending"
	// DeliveryStatusDeadLetter matches attempts explicitly marked as dead letters.
	DeliveryStatusDeadLetter = "dead_letter"
)

// DeliveryFilter narrows a delivery query. The zero value means "no narrowing".
// EndpointID and AppID are set from the URL by the handlers, everything else
// comes from query parameters.
type DeliveryFilter struct {
	EndpointID *uuid.UUID
	AppID      *uuid.UUID
	Status     string
	EventType  string
	Search     string
	From       *time.Time
	To         *time.Time
}

// Validate rejects filter values the API does not document.
func (f DeliveryFilter) Validate() error {
	switch f.Status {
	case "", DeliveryStatusSuccess, DeliveryStatusFailed, DeliveryStatusPending, DeliveryStatusDeadLetter:
		return nil
	}
	return fmt.Errorf("status must be one of %s, %s, %s, %s",
		DeliveryStatusSuccess, DeliveryStatusFailed, DeliveryStatusPending, DeliveryStatusDeadLetter)
}

// HasFilters reports whether the operator narrowed the list through query
// parameters. EndpointID and AppID do not count: they come from the URL.
func (f DeliveryFilter) HasFilters() bool {
	return f.Status != "" || f.EventType != "" || f.Search != "" || f.From != nil || f.To != nil
}

// ParseDeliveryFilter builds a filter from query parameters. EndpointID and AppID
// are supplied by the caller because they come from the URL path, not the query.
//
// Accepted parameters: status, event_type, q (response body search), from and to.
// from/to accept either a date (YYYY-MM-DD) or an RFC 3339 timestamp. A date upper
// bound is inclusive: "to=2026-12-10" covers the whole day, while an RFC 3339 upper
// bound is exclusive, which keeps pagination stable.
func ParseDeliveryFilter(values url.Values, endpointID, appID *uuid.UUID) (DeliveryFilter, error) {
	filter := DeliveryFilter{
		EndpointID: endpointID,
		AppID:      appID,
		Status:     strings.TrimSpace(values.Get("status")),
		EventType:  strings.TrimSpace(values.Get("event_type")),
		Search:     strings.TrimSpace(values.Get("q")),
	}

	if err := filter.Validate(); err != nil {
		return DeliveryFilter{}, err
	}

	from, _, err := parseFilterTime(values.Get("from"))
	if err != nil {
		return DeliveryFilter{}, fmt.Errorf("from: %w", err)
	}

	to, toIsDate, err := parseFilterTime(values.Get("to"))
	if err != nil {
		return DeliveryFilter{}, fmt.Errorf("to: %w", err)
	}
	if toIsDate && to != nil {
		// A bare date upper bound covers that whole day, so the query bound is
		// exclusive at the next midnight.
		next := to.Add(24 * time.Hour)
		to = &next
	}
	if from != nil && to != nil && !to.After(*from) {
		return DeliveryFilter{}, fmt.Errorf("to must be after from")
	}

	filter.From = from
	filter.To = to

	return filter, nil
}

// parseFilterTime accepts a bare date or an RFC 3339 timestamp. The second
// return value reports whether the input was a bare date.
func parseFilterTime(raw string) (parsed *time.Time, isDate bool, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false, nil
	}

	if day, dateErr := time.Parse("2006-01-02", raw); dateErr == nil {
		return &day, true, nil
	}

	ts, tsErr := time.Parse(time.RFC3339, raw)
	if tsErr != nil {
		return nil, false, fmt.Errorf("expected YYYY-MM-DD or RFC 3339, got %q", raw)
	}
	ts = ts.UTC()
	return &ts, false, nil
}

// apply narrows q with the filter conditions. It is pure apart from the gorm
// call builder, which makes it testable through gorm's DryRun mode.
func (f DeliveryFilter) apply(q *gorm.DB) *gorm.DB {
	if f.EndpointID != nil {
		q = q.Where("endpoint_id = ?", *f.EndpointID)
	}
	if f.AppID != nil {
		q = q.Where("app_id = ?", *f.AppID)
	}

	switch f.Status {
	case DeliveryStatusSuccess:
		q = q.Where("success = ?", true)
	case DeliveryStatusFailed:
		q = q.Where("success = ? AND (dead_letter = ? OR next_retry_at IS NULL)", false, true)
	case DeliveryStatusPending:
		q = q.Where("success = ? AND dead_letter = ? AND next_retry_at IS NOT NULL", false, false)
	case DeliveryStatusDeadLetter:
		q = q.Where("dead_letter = ?", true)
	}

	if f.EventType != "" {
		q = q.Where("event_type = ?", f.EventType)
	}
	if f.Search != "" {
		q = q.Where("response_body ILIKE ?", "%"+f.Search+"%")
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}

	return q
}
