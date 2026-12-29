package authapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestActivityLogsListGetAndEventTypes(t *testing.T) {
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-1" {
			t.Errorf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/activity-logs":
			if r.URL.Query().Get("page") != "2" || r.URL.Query().Get("limit") != "10" ||
				r.URL.Query().Get("event_type") != "LOGIN" ||
				r.URL.Query().Get("start_date") != "2026-01-01" ||
				r.URL.Query().Get("end_date") != "2026-01-31" {
				t.Errorf("query = %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{
					"id": "log-1", "event_type": "LOGIN", "timestamp": "2026-01-02T00:00:00Z",
				}},
				"pagination": map[string]any{"page": 2, "limit": 10, "total_records": 11},
			})
		case "/activity-logs/log-1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "log-1", "event_type": "LOGIN", "details": map[string]any{"method": "password"},
			})
		case "/activity-logs/event-types":
			_ = json.NewEncoder(w).Encode(map[string]any{"event_types": []string{"LOGIN", "LOGOUT"}})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})

	page, err := client.ActivityLogs(context.Background(), ActivityLogQuery{
		Page: 2, Limit: 10, EventType: "LOGIN", StartDate: "2026-01-01", EndDate: "2026-01-31",
	})
	if err != nil {
		t.Fatalf("ActivityLogs: %v", err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != "log-1" || page.Pagination.TotalRecords != 11 {
		t.Fatalf("unexpected page: %+v", page)
	}

	log, err := client.ActivityLog(context.Background(), "log-1")
	if err != nil {
		t.Fatalf("ActivityLog: %v", err)
	}
	if log.EventType != "LOGIN" || log.Details == nil {
		t.Fatalf("unexpected log: %+v", log)
	}
	if _, err := client.ActivityLog(context.Background(), ""); err == nil {
		t.Fatal("empty activity-log ID must fail")
	}

	types, err := client.ActivityLogEventTypes(context.Background())
	if err != nil || len(types) != 2 || types[1] != "LOGOUT" {
		t.Fatalf("ActivityLogEventTypes = %#v, %v", types, err)
	}
}

func TestExportActivityLogsJSONAndCSV(t *testing.T) {
	client := authenticatedTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/activity-logs/export" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("event_type") != "LOGIN" {
			t.Errorf("event_type = %q", r.URL.Query().Get("event_type"))
		}
		switch r.URL.Query().Get("format") {
		case "csv":
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("X-Export-Truncated", "true")
			_, _ = w.Write([]byte("\xef\xbb\xbfid,event_type\nlog-1,LOGIN\n"))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Export-Truncated", "false")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data":        []map[string]any{{"id": "log-1", "event_type": "LOGIN"}},
				"count":       1,
				"truncated":   false,
				"exported_at": "2026-01-02T00:00:00Z",
			})
		}
	})

	jsonResult, err := client.ExportActivityLogs(context.Background(), ActivityLogExportQuery{EventType: "LOGIN"})
	if err != nil {
		t.Fatalf("json export: %v", err)
	}
	if jsonResult.Format != "json" || jsonResult.JSON == nil || jsonResult.Truncated || jsonResult.JSON.Count != 1 {
		t.Fatalf("unexpected JSON export: %+v", jsonResult)
	}

	csvResult, err := client.ExportActivityLogs(context.Background(), ActivityLogExportQuery{Format: "csv", EventType: "LOGIN"})
	if err != nil {
		t.Fatalf("csv export: %v", err)
	}
	if !csvResult.Truncated || !strings.HasPrefix(csvResult.CSV, "\xef\xbb\xbf") || !strings.Contains(csvResult.CSV, "log-1,LOGIN") {
		t.Fatalf("unexpected CSV export: %+v", csvResult)
	}
	if _, err := client.ExportActivityLogs(context.Background(), ActivityLogExportQuery{Format: "xlsx"}); err == nil {
		t.Fatal("unsupported export format must fail")
	}
}
