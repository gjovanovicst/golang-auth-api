package ingest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type fakeStore struct {
	app         *models.Application
	events      []*models.EmailBounceEvent
	seen        map[string]bool
	suppressed  []fakeSuppression
	softCounts  int64
	recordCalls int
}

type fakeSuppression struct {
	email     string
	reason    string
	source    string
	note      string
	expiresAt *time.Time
}

func (f *fakeStore) LoadApplication(appID uuid.UUID) (*models.Application, error) {
	if f.app == nil {
		return nil, errors.New("not found")
	}
	return f.app, nil
}

func (f *fakeStore) RecordEvent(event *models.EmailBounceEvent) (bool, error) {
	f.recordCalls++
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	key := event.Provider + "|" + event.EventKey
	if f.seen[key] {
		return false, nil
	}
	f.seen[key] = true
	f.events = append(f.events, event)
	return true, nil
}

func (f *fakeStore) CountSoftBounces(uuid.UUID, string, time.Time) (int64, error) {
	return f.softCounts, nil
}

func (f *fakeStore) FindSuppression(uuid.UUID, string, time.Time) (*models.EmailSuppression, error) {
	if f.suppressed == nil {
		return nil, nil
	}
	for _, entry := range f.suppressed {
		return &models.EmailSuppression{Email: entry.email, Reason: entry.reason}, nil
	}
	return nil, nil
}

func (f *fakeStore) Suppress(appID uuid.UUID, emailAddress, reason, source, note string, expiresAt *time.Time) error {
	f.suppressed = append(f.suppressed, fakeSuppression{
		email: emailAddress, reason: reason, source: source, note: note, expiresAt: expiresAt,
	})
	return nil
}

type stubAdapter struct {
	name   string
	events []Event
	err    error
}

func (a stubAdapter) Name() string { return a.name }

func (a stubAdapter) Parse(*http.Request, []byte, Config) ([]Event, error) {
	return a.events, a.err
}

type harness struct {
	store *fakeStore
	audit []auditRecord
	h     *Handler
	now   time.Time
}

type auditRecord struct {
	provider string
	event    Event
	reason   string
}

func newHarness(t *testing.T, threshold, windowHours, expiryDays int, events ...Event) *harness {
	t.Helper()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	app := &models.Application{
		ID:                         uuid.New(),
		EmailSoftBounceThreshold:   threshold,
		EmailSoftBounceWindowHours: windowHours,
		EmailSoftBounceExpiryDays:  expiryDays,
	}
	store := &fakeStore{app: app}
	h := &Handler{
		store:    store,
		adapters: map[string]Adapter{"fake": stubAdapter{name: "fake", events: events}},
		now:      func() time.Time { return now },
	}
	harness := &harness{store: store, h: h, now: now}
	h.audit = func(appID uuid.UUID, provider string, event Event, reason string) {
		harness.audit = append(harness.audit, auditRecord{provider: provider, event: event, reason: reason})
	}
	return harness
}

func (h *harness) setEvents(events ...Event) {
	h.h.adapters["fake"] = stubAdapter{name: "fake", events: events}
}

func (h *harness) ingest(t *testing.T, provider string) (Summary, error) {
	t.Helper()
	return h.h.Ingest(context.Background(), h.store.app.ID, provider, httptest.NewRequest(http.MethodPost, "/", nil), []byte(`{}`))
}

func TestIngestHardBounceSuppressesPermanentlyAndAudits(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindHardBounce, Email: "User@Example.com", EventID: "e1", MessageID: "m1"})

	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Received != 1 || summary.Recorded != 1 || summary.Suppressed != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(harness.store.suppressed) != 1 {
		t.Fatalf("expected one suppression, got %+v", harness.store.suppressed)
	}
	entry := harness.store.suppressed[0]
	if entry.email != "user@example.com" || entry.reason != models.SuppressionReasonHardBounce || entry.source != "fake" || entry.expiresAt != nil {
		t.Fatalf("unexpected suppression: %+v", entry)
	}
	if len(harness.audit) != 1 || harness.audit[0].provider != "fake" || harness.audit[0].event.Kind != KindHardBounce || harness.audit[0].reason != models.SuppressionReasonHardBounce {
		t.Fatalf("unexpected audit: %+v", harness.audit)
	}
}

func TestIngestComplaintSuppressesAsComplaint(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindComplaint, Email: "c@example.com", EventID: "e-complaint"})
	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Suppressed != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if got := harness.store.suppressed[0].reason; got != models.SuppressionReasonComplaint {
		t.Fatalf("reason: got %q", got)
	}
}

func TestIngestSoftBounceSuppressesAtThresholdWithExpiry(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindSoftBounce, Email: "soft@example.com", EventID: "e-soft"})

	// 1 and 2 soft bounces: recorded, below threshold, nothing suppressed.
	harness.setEvents(Event{Kind: KindSoftBounce, Email: "soft@example.com", EventID: "e-soft-1"})
	harness.store.softCounts = 1
	if summary, err := harness.ingest(t, "fake"); err != nil {
		t.Fatalf("Ingest: %v", err)
	} else if summary.Suppressed != 0 || summary.BelowThreshold != 1 {
		t.Fatalf("below threshold: summary %+v", summary)
	}
	harness.setEvents(Event{Kind: KindSoftBounce, Email: "soft@example.com", EventID: "e-soft-2"})
	harness.store.softCounts = 2
	if summary, err := harness.ingest(t, "fake"); err != nil {
		t.Fatalf("Ingest: %v", err)
	} else if summary.Suppressed != 0 || summary.BelowThreshold != 1 {
		t.Fatalf("below threshold: summary %+v", summary)
	}
	if len(harness.store.suppressed) != 0 {
		t.Fatalf("nothing must be suppressed below threshold: %+v", harness.store.suppressed)
	}

	// Third: suppressed with an expiry now + 30 days.
	harness.setEvents(Event{Kind: KindSoftBounce, Email: "soft@example.com", EventID: "e-soft-3"})
	harness.store.softCounts = 3
	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Suppressed != 1 {
		t.Fatalf("threshold: summary %+v", summary)
	}
	entry := harness.store.suppressed[0]
	if entry.reason != models.SuppressionReasonSoftBounce {
		t.Fatalf("reason: %q", entry.reason)
	}
	if entry.expiresAt == nil || !entry.expiresAt.Equal(harness.now.Add(30*24*time.Hour)) {
		t.Fatalf("expiry: %v", entry.expiresAt)
	}
	if len(harness.audit) != 1 || harness.audit[0].reason != models.SuppressionReasonSoftBounce {
		t.Fatalf("audit: %+v", harness.audit)
	}

	// A fourth event is a duplicate of e-soft: counted as duplicate, no new audit.
	harness.store.softCounts = 4
	summary, err = harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest duplicate: %v", err)
	}
	if summary.Duplicates != 1 || len(harness.audit) != 1 {
		t.Fatalf("duplicate: summary %+v audit %+v", summary, harness.audit)
	}
}

func TestIngestUsesDefaultSoftBouncePolicyWhenUnset(t *testing.T) {
	harness := newHarness(t, 0, 0, 0, Event{Kind: KindSoftBounce, Email: "s@example.com", EventID: "e"})

	// Default threshold is 3.
	harness.setEvents(Event{Kind: KindSoftBounce, Email: "s@example.com", EventID: "e-def-1"})
	harness.store.softCounts = 2
	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Suppressed != 0 {
		t.Fatalf("2 events must be below the default threshold: %+v", summary)
	}

	harness.setEvents(Event{Kind: KindSoftBounce, Email: "s@example.com", EventID: "e-def-2"})
	harness.store.softCounts = 3
	summary, err = harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Suppressed != 1 {
		t.Fatalf("3 events must reach the default threshold: %+v", summary)
	}
	if entry := harness.store.suppressed[0]; entry.expiresAt == nil || !entry.expiresAt.Equal(harness.now.Add(DefaultSoftBounceExpiry)) {
		t.Fatalf("default expiry: %v", entry.expiresAt)
	}
}

func TestIngestDroppedIsRecordedNotSuppressed(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindDropped, Email: "drop@example.com", EventID: "e-drop"})
	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Dropped != 1 || summary.Suppressed != 0 || len(harness.store.suppressed) != 0 {
		t.Fatalf("dropped must not suppress: summary %+v suppressions %+v", summary, harness.store.suppressed)
	}
	if len(harness.audit) != 0 {
		t.Fatalf("dropped must not audit a suppression: %+v", harness.audit)
	}
}

func TestIngestExistingPermanentSuppressionIsNotDowngraded(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindHardBounce, Email: "p@example.com", EventID: "e1"})
	harness.store.suppressed = []fakeSuppression{{email: "p@example.com", reason: models.SuppressionReasonHardBounce}}

	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.AlreadySuppressed != 1 || summary.Suppressed != 0 || len(harness.store.suppressed) != 1 {
		t.Fatalf("permanent entry must not be rewritten: summary %+v entries %+v", summary, harness.store.suppressed)
	}
}

func TestIngestComplaintUpgradesActiveSoftSuppression(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindComplaint, Email: "s@example.com", EventID: "e1"})
	harness.store.suppressed = []fakeSuppression{{email: "s@example.com", reason: models.SuppressionReasonSoftBounce, expiresAt: &harness.now}}

	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Suppressed != 1 {
		t.Fatalf("soft entry must be upgraded: %+v", summary)
	}
	last := harness.store.suppressed[len(harness.store.suppressed)-1]
	if last.reason != models.SuppressionReasonComplaint || last.expiresAt != nil {
		t.Fatalf("upgrade must be permanent: %+v", last)
	}
}

func TestIngestIgnoresInvalidAddressAndUnknownProvider(t *testing.T) {
	harness := newHarness(t, 3, 24, 30, Event{Kind: KindHardBounce, Email: "not-an-address", EventID: "e1"})
	summary, err := harness.ingest(t, "fake")
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if summary.Invalid != 1 || summary.Suppressed != 0 || len(harness.store.events) != 0 {
		t.Fatalf("invalid address must not be stored: summary %+v events %+v", summary, harness.store.events)
	}

	if _, err := harness.ingest(t, "nope"); !errors.Is(err, ErrUnsupportedProvider) {
		t.Fatalf("unknown provider: got %v, want ErrUnsupportedProvider", err)
	}
}

func TestIngestAdapterErrorPassesThrough(t *testing.T) {
	harness := newHarness(t, 3, 24, 30)
	harness.h.adapters["bad"] = stubAdapter{name: "bad", err: ErrUnauthorized}

	if _, err := harness.ingest(t, "bad"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("adapter error: got %v, want ErrUnauthorized", err)
	}
}

func TestApplyEventsUsesTheSharedClassification(t *testing.T) {
	harness := newHarness(t, 3, 24, 30)

	summary, err := harness.h.ApplyEvents(context.Background(), harness.store.app.ID, "dsn", []Event{{
		Kind:    KindHardBounce,
		Email:   "Hard@Example.com",
		EventID: "<report@example.com>|hard@example.com",
	}})
	if err != nil {
		t.Fatalf("ApplyEvents: %v", err)
	}
	if summary.Received != 1 || summary.Suppressed != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	entry := harness.store.suppressed[0]
	if entry.email != "hard@example.com" || entry.reason != models.SuppressionReasonHardBounce || entry.source != "dsn" {
		t.Fatalf("unexpected suppression: %+v", entry)
	}
	if len(harness.audit) != 1 || harness.audit[0].provider != "dsn" {
		t.Fatalf("unexpected audit: %+v", harness.audit)
	}
}
