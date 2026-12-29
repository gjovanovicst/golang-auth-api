package webhook

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestClaimPendingRetriesLeasesDueRows(t *testing.T) {
	if strings.TrimSpace(os.Getenv("DB_HOST")) == "" {
		t.Skip("DB_HOST is not set; skipping PostgreSQL webhook claim test")
	}

	ctx := context.Background()
	admin := claimTestConnect(t, ctx, "postgres")
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	dbName := "auth_webhook_claim_test_" + hex.EncodeToString(random[:])
	if _, err := admin.Exec(ctx, `CREATE DATABASE "`+dbName+`"`); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create webhook claim test database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, `DROP DATABASE IF EXISTS "`+dbName+`" WITH (FORCE)`)
		_ = admin.Close(ctx)
	})

	conn := claimTestConnect(t, ctx, dbName)
	defer conn.Close(ctx)

	// Base shape before the additive claim/lease migration. Deliberately minimal: this
	// test exercises the claim SQL and lease lifecycle, not the whole webhook schema.
	if _, err := conn.Exec(ctx, `
		CREATE TABLE webhook_deliveries (
			id UUID PRIMARY KEY,
			endpoint_id UUID NOT NULL,
			app_id UUID NOT NULL,
			event_type VARCHAR(64) NOT NULL,
			payload TEXT NOT NULL,
			attempt INT NOT NULL DEFAULT 1,
			status_code INT DEFAULT 0,
			response_body TEXT,
			latency_ms BIGINT DEFAULT 0,
			success BOOLEAN NOT NULL DEFAULT FALSE,
			error_message TEXT,
			next_retry_at TIMESTAMPTZ,
			dead_letter BOOLEAN NOT NULL DEFAULT FALSE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`); err != nil {
		t.Fatalf("create base delivery table: %v", err)
	}
	claimTestExecFile(t, ctx, conn, filepath.Join("..", "..", "migrations", "20261240_add_webhook_claim_lease.sql"))

	db, err := gorm.Open(postgres.Open(claimTestDSN(dbName)), &gorm.Config{})
	if err != nil {
		t.Fatalf("open claim test database: %v", err)
	}
	repo := NewRepository(db)

	now := time.Now().UTC().Truncate(time.Microsecond)
	due := now.Add(-time.Minute)
	future := now.Add(time.Hour)
	create := func(success, deadLetter bool, next *time.Time) *models.WebhookDelivery {
		d := &models.WebhookDelivery{
			ID:          uuid.New(),
			EndpointID:  uuid.New(),
			AppID:       uuid.New(),
			EventType:   "user.login",
			Payload:     `{"ok":true}`,
			Attempt:     1,
			Success:     success,
			DeadLetter:  deadLetter,
			NextRetryAt: next,
		}
		if err := repo.CreateDelivery(d); err != nil {
			t.Fatalf("create delivery: %v", err)
		}
		return d
	}

	first := create(false, false, &due)
	second := create(false, false, &due)
	create(false, false, &future) // not due
	create(false, true, &due)     // dead letter never claimed
	create(true, false, &due)     // success never claimed

	claimed, err := repo.ClaimPendingRetries(now, now.Add(time.Minute), "worker-a", 10)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(claimed) != 2 {
		t.Fatalf("claimed %d rows, want 2", len(claimed))
	}
	seen := map[uuid.UUID]bool{}
	for _, d := range claimed {
		seen[d.ID] = true
		if d.ClaimedBy != "worker-a" || d.ClaimedUntil == nil {
			t.Fatalf("claimed row %s has owner=%q until=%v", d.ID, d.ClaimedBy, d.ClaimedUntil)
		}
	}
	if !seen[first.ID] || !seen[second.ID] {
		t.Fatalf("claimed ids=%v, want %s and %s", seen, first.ID, second.ID)
	}

	other, err := repo.ClaimPendingRetries(now, now.Add(time.Minute), "worker-b", 10)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if len(other) != 0 {
		t.Fatalf("second worker claimed %d rows while leases were active", len(other))
	}

	// Leases expire: a later tick can reclaim the same due rows.
	later := now.Add(2 * time.Minute)
	reclaimed, err := repo.ClaimPendingRetries(later, later.Add(time.Minute), "worker-b", 10)
	if err != nil {
		t.Fatalf("reclaim: %v", err)
	}
	if len(reclaimed) != 2 {
		t.Fatalf("reclaimed %d rows, want 2", len(reclaimed))
	}

	// Release is owner-scoped; a different worker cannot drop the active lease.
	if err := repo.ReleaseRetryClaim(reclaimed[0].ID, "worker-a"); err != nil {
		t.Fatalf("mismatched release: %v", err)
	}
	var row models.WebhookDelivery
	if err := db.First(&row, "id = ?", reclaimed[0].ID).Error; err != nil {
		t.Fatalf("reload claimed row: %v", err)
	}
	if row.ClaimedBy != "worker-b" || row.ClaimedUntil == nil {
		t.Fatalf("mismatched release changed claim: owner=%q until=%v", row.ClaimedBy, row.ClaimedUntil)
	}

	if err := repo.ReleaseRetryClaim(reclaimed[0].ID, "worker-b"); err != nil {
		t.Fatalf("release: %v", err)
	}
	var released models.WebhookDelivery
	if err := db.First(&released, "id = ?", reclaimed[0].ID).Error; err != nil {
		t.Fatalf("reload released row: %v", err)
	}
	if released.ClaimedBy != "" || released.ClaimedUntil != nil {
		t.Fatalf("released claim still set: owner=%q until=%v", released.ClaimedBy, released.ClaimedUntil)
	}

	// Clearing the schedule drops both the retry timestamp and any lease.
	if err := repo.ClearRetrySchedule(reclaimed[1].ID); err != nil {
		t.Fatalf("clear schedule: %v", err)
	}
	var cleared models.WebhookDelivery
	if err := db.First(&cleared, "id = ?", reclaimed[1].ID).Error; err != nil {
		t.Fatalf("reload cleared row: %v", err)
	}
	if cleared.NextRetryAt != nil || cleared.ClaimedBy != "" || cleared.ClaimedUntil != nil {
		t.Fatalf("cleared row still scheduled/claimed: next=%v owner=%q until=%v", cleared.NextRetryAt, cleared.ClaimedBy, cleared.ClaimedUntil)
	}

	// The rollback is additive-safe and removes only the new lease columns.
	claimTestExecFile(t, ctx, conn, filepath.Join("..", "..", "migrations", "20261240_add_webhook_claim_lease_rollback.sql"))
	var columnCount int
	if err := conn.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'webhook_deliveries' AND column_name IN ('claimed_by', 'claimed_until')`).Scan(&columnCount); err != nil {
		t.Fatalf("inspect rollback columns: %v", err)
	}
	if columnCount != 0 {
		t.Fatalf("rollback left %d claim columns", columnCount)
	}
}

func claimTestConnect(t *testing.T, ctx context.Context, database string) *pgx.Conn {
	t.Helper()
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), port), Path: "/" + database}
	user := os.Getenv("DB_USER")
	pass := os.Getenv("DB_PASSWORD")
	if pass != "" {
		u.User = url.UserPassword(user, pass)
	} else {
		u.User = url.User(user)
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		t.Fatal(err)
	}
	cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func claimTestDSN(database string) string {
	port := os.Getenv("DB_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{Scheme: "postgres", Host: net.JoinHostPort(os.Getenv("DB_HOST"), port), Path: "/" + database}
	user := os.Getenv("DB_USER")
	pass := os.Getenv("DB_PASSWORD")
	if pass != "" {
		u.User = url.UserPassword(user, pass)
	} else {
		u.User = url.User(user)
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	return u.String()
}

func claimTestExecFile(t *testing.T, ctx context.Context, conn *pgx.Conn, path string) {
	t.Helper()
	sqlBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migration %s: %v", path, err)
	}
	if _, err := conn.Exec(ctx, string(sqlBytes)); err != nil {
		t.Fatalf("execute migration %s: %v", path, err)
	}
}
