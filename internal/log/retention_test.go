package log

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func intPtr(v int) *int { return &v }

func TestResolveRetentionDaysPrecedence(t *testing.T) {
	cases := []struct {
		name     string
		override *int
		global   *int
		fallback int
		want     int
	}{
		{name: "app override wins", override: intPtr(30), global: intPtr(180), fallback: 90, want: 30},
		{name: "global wins over fallback", override: nil, global: intPtr(365), fallback: 90, want: 365},
		{name: "fallback when neither set", override: nil, global: nil, fallback: 180, want: 180},
		{name: "default when everything empty", override: nil, global: nil, fallback: 0, want: DefaultAuditRetentionDays},
		{name: "zero override is ignored", override: intPtr(0), global: intPtr(365), fallback: 90, want: 365},
		{name: "zero global is ignored", override: nil, global: intPtr(0), fallback: 120, want: 120},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := ResolveRetentionDays(testCase.override, testCase.global, testCase.fallback); got != testCase.want {
				t.Fatalf("got %d, want %d", got, testCase.want)
			}
		})
	}
}

func TestParseAuditRetentionDays(t *testing.T) {
	for _, valid := range []string{"1", "90", "365", " 180 ", "3650"} {
		if _, err := ParseAuditRetentionDays(valid); err != nil {
			t.Fatalf("value %q must be valid: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "0", "-1", "3651", "abc", "90d"} {
		if _, err := ParseAuditRetentionDays(invalid); err == nil {
			t.Fatalf("value %q must be rejected", invalid)
		}
	}
	if days, _ := ParseAuditRetentionDays(" 180 "); days != 180 {
		t.Fatalf("whitespace must be trimmed, got %d", days)
	}
}

func TestRetentionUpdateSQLScopes(t *testing.T) {
	appID := uuid.New()

	globalSQL, globalArgs := retentionUpdateSQL(nil, 180)
	if !strings.Contains(globalSQL, "app_id NOT IN (SELECT id FROM applications WHERE audit_retention_days IS NOT NULL)") {
		t.Fatalf("global scope must exclude applications with an override, got:\n%s", globalSQL)
	}
	if !strings.Contains(globalSQL, "make_interval(days => ?)") {
		t.Fatalf("global scope must set expires_at with make_interval, got:\n%s", globalSQL)
	}
	if len(globalArgs) != 1 || globalArgs[0] != 180 {
		t.Fatalf("global args: %v", globalArgs)
	}

	appSQL, appArgs := retentionUpdateSQL(&appID, 30)
	if !strings.Contains(appSQL, "WHERE app_id = ?") {
		t.Fatalf("application scope must filter by app_id, got:\n%s", appSQL)
	}
	if strings.Contains(appSQL, "audit_retention_days IS NOT NULL") {
		t.Fatalf("application scope must not use the overflow-exclusion subquery, got:\n%s", appSQL)
	}
	if len(appArgs) != 2 || appArgs[0] != 30 || appArgs[1] != appID {
		t.Fatalf("application args: %v", appArgs)
	}
}

func TestRetentionUpdateSQLSeverityFallback(t *testing.T) {
	appID := uuid.New()

	sql, args := retentionUpdateSQL(&appID, 0)
	if !strings.Contains(sql, "CASE severity") {
		t.Fatalf("clearing a preset must rebuild expires_at from severity defaults, got:\n%s", sql)
	}
	if len(args) != 4 {
		t.Fatalf("expected three severity defaults plus the app id, got %d args", len(args))
	}
	if args[3] != appID {
		t.Fatalf("last arg must be the app id, got %v", args[3])
	}

	globalSQL, globalArgs := retentionUpdateSQL(nil, 0)
	if !strings.Contains(globalSQL, "audit_retention_days IS NOT NULL") {
		t.Fatalf("global fallback must still exclude apps with overrides, got:\n%s", globalSQL)
	}
	if len(globalArgs) != 3 {
		t.Fatalf("expected three severity defaults, got %d args", len(globalArgs))
	}
}
