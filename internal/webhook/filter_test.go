package webhook

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestParseDeliveryFilterStatusAndSearch(t *testing.T) {
	endpointID := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	tests := []struct {
		name       string
		query      string
		wantStatus string
		wantEvent  string
		wantSearch string
		wantErr    bool
	}{
		{name: "empty query", query: ""},
		{name: "all filters", query: "status=failed&event_type=user.registered&q=timeout", wantStatus: DeliveryStatusFailed, wantEvent: "user.registered", wantSearch: "timeout"},
		{name: "pending status", query: "status=pending", wantStatus: DeliveryStatusPending},
		{name: "dead letter status", query: "status=dead_letter", wantStatus: DeliveryStatusDeadLetter},
		{name: "success status", query: "status=success", wantStatus: DeliveryStatusSuccess},
		{name: "trimmed values", query: "status=+failed+&q=+timeout+", wantStatus: DeliveryStatusFailed, wantSearch: "timeout"},
		{name: "unknown status", query: "status=bogus", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			values, err := url.ParseQuery(tt.query)
			if err != nil {
				t.Fatalf("bad test query: %v", err)
			}

			filter, err := ParseDeliveryFilter(values, &endpointID, nil)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if filter.Status != tt.wantStatus {
				t.Errorf("status = %q, want %q", filter.Status, tt.wantStatus)
			}
			if filter.EventType != tt.wantEvent {
				t.Errorf("event_type = %q, want %q", filter.EventType, tt.wantEvent)
			}
			if filter.Search != tt.wantSearch {
				t.Errorf("search = %q, want %q", filter.Search, tt.wantSearch)
			}
			if filter.EndpointID == nil || *filter.EndpointID != endpointID {
				t.Errorf("endpoint scope was not applied")
			}
		})
	}
}

func TestParseDeliveryFilterTimeRange(t *testing.T) {
	endpointID := uuid.MustParse("11111111-1111-1111-1111-111111111111")

	t.Run("bare dates cover whole days", func(t *testing.T) {
		values := url.Values{"from": {"2026-12-01"}, "to": {"2026-12-10"}}
		filter, err := ParseDeliveryFilter(values, &endpointID, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		wantFrom := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		wantTo := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC) // exclusive next midnight
		if filter.From == nil || !filter.From.Equal(wantFrom) {
			t.Errorf("from = %v, want %v", filter.From, wantFrom)
		}
		if filter.To == nil || !filter.To.Equal(wantTo) {
			t.Errorf("to = %v, want %v", filter.To, wantTo)
		}
	})

	t.Run("RFC 3339 bounds are kept", func(t *testing.T) {
		values := url.Values{"from": {"2026-12-01T10:00:00Z"}, "to": {"2026-12-02T10:00:00Z"}}
		filter, err := ParseDeliveryFilter(values, &endpointID, nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
		if filter.To == nil || !filter.To.Equal(want) {
			t.Errorf("to = %v, want %v (no day expansion for timestamps)", filter.To, want)
		}
	})

	t.Run("unparseable date", func(t *testing.T) {
		values := url.Values{"from": {"yesterday"}}
		if _, err := ParseDeliveryFilter(values, &endpointID, nil); err == nil {
			t.Fatal("expected an error for an unparseable date")
		}
	})

	t.Run("to before from", func(t *testing.T) {
		values := url.Values{"from": {"2026-12-10"}, "to": {"2026-12-01"}}
		if _, err := ParseDeliveryFilter(values, &endpointID, nil); err == nil {
			t.Fatal("expected an error when to < from")
		}
	})
}

func TestDeliveryFilterHasFilters(t *testing.T) {
	endpointID := uuid.New()
	if (DeliveryFilter{EndpointID: &endpointID}).HasFilters() {
		t.Error("URL scope alone must not count as a user filter")
	}
	if !(DeliveryFilter{Status: DeliveryStatusFailed}).HasFilters() {
		t.Error("status must count as a filter")
	}
	if !(DeliveryFilter{Search: "x"}).HasFilters() {
		t.Error("search must count as a filter")
	}
}

// dryRunDB returns a gorm handle that builds SQL without a database connection.
// The driver only dials when a statement actually executes; DryRun stops short of that.
func dryRunDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(
		postgres.New(postgres.Config{DSN: "host=127.0.0.1 port=1 user=none password=none dbname=none sslmode=disable"}),
		&gorm.Config{
			DryRun:               true,
			DisableAutomaticPing: true,
			Logger:               logger.Discard,
		},
	)
	if err != nil {
		t.Fatalf("failed to open dry-run gorm handle: %v", err)
	}
	return db
}

func TestDeliveryFilterApplySQL(t *testing.T) {
	db := dryRunDB(t)
	endpointID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	appID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name  string
		fltr  DeliveryFilter
		wants []string
	}{
		{
			name:  "scope only",
			fltr:  DeliveryFilter{EndpointID: &endpointID},
			wants: []string{"endpoint_id = $1"},
		},
		{
			name:  "app scope",
			fltr:  DeliveryFilter{AppID: &appID},
			wants: []string{"app_id = $1"},
		},
		{
			name:  "success",
			fltr:  DeliveryFilter{EndpointID: &endpointID, Status: DeliveryStatusSuccess},
			wants: []string{"success = $2"},
		},
		{
			name:  "failed means dead letter or no retry scheduled",
			fltr:  DeliveryFilter{EndpointID: &endpointID, Status: DeliveryStatusFailed},
			wants: []string{"success = $2 AND (dead_letter = $3 OR next_retry_at IS NULL)"},
		},
		{
			name:  "pending means retry scheduled and not dead lettered",
			fltr:  DeliveryFilter{EndpointID: &endpointID, Status: DeliveryStatusPending},
			wants: []string{"success = $2 AND dead_letter = $3 AND next_retry_at IS NOT NULL"},
		},
		{
			name:  "dead letter",
			fltr:  DeliveryFilter{EndpointID: &endpointID, Status: DeliveryStatusDeadLetter},
			wants: []string{"dead_letter = $2"},
		},
		{
			name:  "event type and body search",
			fltr:  DeliveryFilter{EndpointID: &endpointID, EventType: "user.registered", Search: "timeout"},
			wants: []string{"event_type = $2", "response_body ILIKE $3"},
		},
		{
			name:  "time range is half open",
			fltr:  DeliveryFilter{EndpointID: &endpointID, From: &from, To: &to},
			wants: []string{"created_at >= $2", "created_at < $3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out []models.WebhookDelivery
			stmt := tt.fltr.apply(db.Model(&models.WebhookDelivery{})).Find(&out).Statement
			sql := stmt.SQL.String()

			for _, want := range tt.wants {
				if !strings.Contains(sql, want) {
					t.Errorf("generated SQL %q does not contain %q", sql, want)
				}
			}
		})
	}
}
