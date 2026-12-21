package email

import (
	"errors"
	"testing"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type fakeSuppressionStore struct {
	suppressed bool
	reason     string
	err        error
	upserted   *models.EmailSuppression
}

func (f *fakeSuppressionStore) IsSuppressed(uuid.UUID, string, time.Time) (bool, string, error) {
	return f.suppressed, f.reason, f.err
}

func (f *fakeSuppressionStore) UpsertSuppression(entry *models.EmailSuppression) error {
	f.upserted = entry
	return f.err
}

func (f *fakeSuppressionStore) ListSuppressions(*uuid.UUID, string, int, int) ([]models.EmailSuppression, int64, error) {
	return nil, 0, f.err
}

func (f *fakeSuppressionStore) DeleteSuppression(uuid.UUID) error {
	return f.err
}

func TestNormalizeSuppressionEmail(t *testing.T) {
	cases := map[string]struct {
		input string
		want  string
		err   bool
	}{
		"bare":         {"User@Example.COM", "user@example.com", false},
		"display name": {"Auth API <User@Example.com>", "user@example.com", false},
		"padded":       {"  user@example.com  ", "user@example.com", false},
		"empty":        {"", "", true},
		"missing at":   {"example.com", "", true},
		"no domain":    {"user@", "", true},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := NormalizeSuppressionEmail(testCase.input)
			if testCase.err {
				if err == nil {
					t.Fatalf("expected an error for %q", testCase.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != testCase.want {
				t.Fatalf("got %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestValidateSuppressionReason(t *testing.T) {
	for _, reason := range []string{
		models.SuppressionReasonHardBounce,
		models.SuppressionReasonSoftBounce,
		models.SuppressionReasonComplaint,
		models.SuppressionReasonManual,
	} {
		if err := ValidateSuppressionReason(reason); err != nil {
			t.Fatalf("%s should be valid: %v", reason, err)
		}
	}
	if err := ValidateSuppressionReason("other"); !errors.Is(err, ErrInvalidSuppression) {
		t.Fatalf("expected ErrInvalidSuppression, got %v", err)
	}
}

func TestSuppressedAddressIsNotSent(t *testing.T) {
	// The service has no resolver, renderer or sender: if the suppression check did not
	// return early, SendEmailWithContext would panic instead of returning nil.
	service := &Service{suppressions: &fakeSuppressionStore{suppressed: true}}

	err := service.SendEmailWithContext(uuid.New(), "verify_email", "blocked@example.com", nil, map[string]string{})
	if err != nil {
		t.Fatalf("a suppressed send must be a silent no-op, got %v", err)
	}
}

func TestSuppressionLookupFailureSendsAnyway(t *testing.T) {
	service := &Service{suppressions: &fakeSuppressionStore{err: errors.New("database down")}}

	if service.IsSuppressed(uuid.New(), "user@example.com") {
		t.Fatal("a failing lookup must not suppress the address")
	}
}

func TestSuppressNormalizesAndDefaults(t *testing.T) {
	store := &fakeSuppressionStore{}
	service := &Service{suppressions: store}

	entry, err := service.Suppress(uuid.New(), "User@Example.com", models.SuppressionReasonManual, "", "", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if entry.Email != "user@example.com" {
		t.Fatalf("email was not normalized: %q", entry.Email)
	}
	if entry.Source != "manual" {
		t.Fatalf("source default: got %q", entry.Source)
	}
	if store.upserted != entry {
		t.Fatal("the entry was not handed to the store")
	}
}

func TestSuppressRejectsInvalidReason(t *testing.T) {
	service := &Service{suppressions: &fakeSuppressionStore{}}

	_, err := service.Suppress(uuid.New(), "user@example.com", "bogus", "manual", "", nil)
	if !errors.Is(err, ErrInvalidSuppression) {
		t.Fatalf("expected ErrInvalidSuppression, got %v", err)
	}
}
