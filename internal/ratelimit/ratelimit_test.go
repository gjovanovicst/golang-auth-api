package ratelimit

import (
	"testing"

	"github.com/google/uuid"
)

func TestPolicyForClass(t *testing.T) {
	policy := Policy{LoginPerMin: 60, RegisterPerMin: 10, TwoFAPerMin: 20, APIPerMin: 120}

	cases := map[string]int{
		"login":    60,
		"register": 10,
		"2fa":      20,
		"api":      120,
		"unknown":  0,
	}
	for class, want := range cases {
		if got := policy.ForClass(class); got != want {
			t.Fatalf("class %q: got %d, want %d", class, got, want)
		}
	}

	if got := (Policy{}).ForClass("login"); got != 0 {
		t.Fatalf("empty policy must return 0, got %d", got)
	}
}

func TestCacheKeyIsPerApplication(t *testing.T) {
	first := uuid.New()
	second := uuid.New()

	if cacheKey(first) == cacheKey(second) {
		t.Fatal("two applications must not share a cache key")
	}
	if cacheKey(first) != "ratelimit:policy:"+first.String() {
		t.Fatalf("unexpected cache key %q", cacheKey(first))
	}
}
