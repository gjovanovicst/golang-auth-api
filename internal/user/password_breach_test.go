package user

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gjovanovicst/auth_api/internal/breach"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

type fakeBreachChecker struct {
	breached    bool
	count       int
	err         error
	calls       int
	gotPassword string
	gotMinCount int
}

func (f *fakeBreachChecker) Check(_ context.Context, password string, minCount int) (bool, int, error) {
	f.calls++
	f.gotPassword = password
	f.gotMinCount = minCount
	return f.breached, f.count, f.err
}

func newBreachTestService(checker *fakeBreachChecker) *Service {
	return &Service{BreachChecker: checker}
}

func TestCheckPasswordBreachDisabledAllows(t *testing.T) {
	checker := &fakeBreachChecker{breached: true, count: 5}
	service := newBreachTestService(checker)
	app := &models.Application{ID: uuid.New(), PwBreachCheckEnabled: false}

	if err := service.CheckPasswordBreach("password", app); err != nil {
		t.Fatalf("disabled check must allow: %v", err)
	}
	if checker.calls != 0 {
		t.Fatalf("the checker must not be called when disabled, calls=%d", checker.calls)
	}
}

func TestCheckPasswordBreachWithoutCheckerAllows(t *testing.T) {
	service := &Service{}
	app := &models.Application{ID: uuid.New(), PwBreachCheckEnabled: true}

	if err := service.CheckPasswordBreach("password", app); err != nil {
		t.Fatalf("missing checker must fail open: %v", err)
	}
	if err := service.CheckPasswordBreach("password", nil); err != nil {
		t.Fatalf("nil application must be a no-op: %v", err)
	}
}

func TestCheckPasswordBreachRejectsKnownPassword(t *testing.T) {
	checker := &fakeBreachChecker{breached: true, count: 12345}
	service := newBreachTestService(checker)
	app := &models.Application{ID: uuid.New(), PwBreachCheckEnabled: true}

	err := service.CheckPasswordBreach("password", app)
	if !errors.Is(err, breach.ErrBreachedPassword) {
		t.Fatalf("expected ErrBreachedPassword, got %v", err)
	}
	if !strings.Contains(err.Error(), "data breach") {
		t.Fatalf("error message should explain the problem: %v", err)
	}
	if checker.gotPassword != "password" {
		t.Fatalf("password passed to checker: %q", checker.gotPassword)
	}
	if checker.gotMinCount != 1 {
		t.Fatalf("zero minimum count must be passed as 1, got %d", checker.gotMinCount)
	}
}

func TestCheckPasswordBreachUsesAppMinimumCount(t *testing.T) {
	checker := &fakeBreachChecker{breached: false, count: 3}
	service := newBreachTestService(checker)
	app := &models.Application{ID: uuid.New(), PwBreachCheckEnabled: true, PwBreachMinCount: 5}

	if err := service.CheckPasswordBreach("password", app); err != nil {
		t.Fatalf("below the configured count must pass: %v", err)
	}
	if checker.gotMinCount != 5 {
		t.Fatalf("minimum count: got %d, want 5", checker.gotMinCount)
	}
}

func TestCheckPasswordBreachFailsOpenOnError(t *testing.T) {
	checker := &fakeBreachChecker{err: errors.New("upstream down")}
	service := newBreachTestService(checker)
	app := &models.Application{ID: uuid.New(), PwBreachCheckEnabled: true}

	if err := service.CheckPasswordBreach("password", app); err != nil {
		t.Fatalf("an upstream error must fail open, got %v", err)
	}
	if checker.calls != 1 {
		t.Fatalf("checker calls: got %d, want 1", checker.calls)
	}
}
