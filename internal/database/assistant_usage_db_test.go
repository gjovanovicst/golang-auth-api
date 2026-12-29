package database_test

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/internal/assistant"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func assistantUsageDSN(database string) string {
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), port), Path: "/" + database}
	if pass := os.Getenv("DB_PASSWORD"); pass != "" {
		u.User = url.UserPassword(os.Getenv("DB_USER"), pass)
	} else {
		u.User = url.User(os.Getenv("DB_USER"))
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	return u.String()
}

// TestAssistantUsageReportPostgres verifies the organisation usage report SQL against the
// migrated schema, including role filtering, provider/model/admin breakdowns and estimates.
func TestAssistantUsageReportPostgres(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL assistant usage report test")
	}
	ctx := context.Background()
	dbName, admin := createMigrationDB(t, ctx)
	defer dropMigrationDB(t, ctx, admin, dbName)
	conn := connectMigrationDB(t, ctx, dbName)
	defer conn.Close(ctx)
	execFile(t, ctx, conn, filepath.Join("testdata", "v1_3_tenancy_fixture.sql"))
	for _, migration := range []string{
		"20261227_add_organizations.sql",
		"20261228_add_admin_key_org_scope.sql",
		"20261229_add_teams.sql",
		"20261230_org_user_identity_foundation.sql",
		"20261231_org_user_identity.sql",
		"20261235_add_ai_settings.sql",
		"20261236_add_assistant_conversations.sql",
		"20261237_add_assistant_actions.sql",
		"20261238_add_organization_sso.sql",
		"20261239_add_ai_operations.sql",
	} {
		execFile(t, ctx, conn, filepath.Join("..", "..", "migrations", migration))
	}
	db, err := gorm.Open(postgres.Open(assistantUsageDSN(dbName)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	orgID := uuid.MustParse(models.DefaultOrganizationID)
	adminID := uuid.MustParse("30000000-0000-0000-0000-000000000001")
	conversation := &models.AssistantConversation{
		ID: uuid.New(), AdminID: adminID, OrganizationID: orgID, Title: "Usage", CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	if err := db.Create(conversation).Error; err != nil {
		t.Fatal(err)
	}
	day1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	day2 := day1.Add(24 * time.Hour)
	messages := []models.AssistantMessage{
		{ID: uuid.New(), ConversationID: conversation.ID, Role: "user", Content: "question", InputTokens: 999, OutputTokens: 999, CreatedAt: day1},
		{ID: uuid.New(), ConversationID: conversation.ID, Role: "assistant", Content: "one", Provider: "openai-compatible", Model: "model-a", UsageSource: "provider", InputTokens: 100, OutputTokens: 50, CreatedAt: day1},
		{ID: uuid.New(), ConversationID: conversation.ID, Role: "assistant", Content: "two", Provider: "anthropic", Model: "model-b", UsageSource: "estimated", InputTokens: 80, OutputTokens: 20, CreatedAt: day2},
		{ID: uuid.New(), ConversationID: conversation.ID, Role: "assistant", Content: "legacy", InputTokens: 10, OutputTokens: 5, CreatedAt: day2},
	}
	if err := db.Create(&messages).Error; err != nil {
		t.Fatal(err)
	}
	store := assistant.NewGormStore(db)
	report, err := store.OrganizationUsage(ctx, orgID, day1.Add(-time.Hour), day2.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.InputTokens != 190 || report.Totals.OutputTokens != 75 || report.Totals.EstimatedTokens != 100 || report.Totals.Messages != 3 {
		t.Fatalf("unexpected totals: %+v", report.Totals)
	}
	if len(report.Daily) != 2 || len(report.Admins) != 1 || report.Admins[0].AdminUsername != "legacy-admin" {
		t.Fatalf("unexpected breakdowns: daily=%+v admins=%+v", report.Daily, report.Admins)
	}
	if len(report.Providers) != 3 {
		t.Fatalf("providers=%+v, want 3 groups (openai, anthropic, legacy)", report.Providers)
	}
	foundLegacy := false
	for _, provider := range report.Providers {
		if provider.Provider == "legacy" && provider.Model == "legacy" {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatalf("historical row was not reported as legacy: %+v", report.Providers)
	}
	since, err := store.OrganizationUsageSince(ctx, orgID, day1.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if since.InputTokens != 190 || since.OutputTokens != 75 || since.EstimatedTokens != 100 {
		t.Fatalf("unexpected since totals: %+v", since)
	}
}
