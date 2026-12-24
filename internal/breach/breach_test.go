package breach

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// "password" has SHA-1 5BAA61E4C9B93F3F0682250B6CF8331B7EE68FD8: prefix 5BAA6,
// suffix 1E4C9B93F3F0682250B6CF8331B7EE68FD8.
const (
	passwordPrefix = "5BAA6"
	passwordSuffix = "1E4C9B93F3F0682250B6CF8331B7EE68FD8"
)

func newTestChecker(t *testing.T, handler http.HandlerFunc) (*Checker, *int32, *time.Time) {
	t.Helper()
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	checker := &Checker{
		client:  server.Client(),
		baseURL: server.URL + "/range/",
		ttl:     defaultTTL,
		now:     func() time.Time { return now },
		cache:   make(map[string]cacheEntry),
	}
	return checker, &requests, &now
}

func TestCheckFindsBreachedPasswordWithAnonymity(t *testing.T) {
	checker, requests, _ := newTestChecker(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/range/"+passwordPrefix {
			t.Errorf("range path: got %q, want only the 5-character prefix", r.URL.Path)
		}
		if strings.Contains(r.URL.String(), passwordSuffix) {
			t.Errorf("full hash suffix leaked in the request: %s", r.URL.String())
		}
		if r.Header.Get("Add-Padding") != "true" {
			t.Errorf("Add-Padding header: got %q", r.Header.Get("Add-Padding"))
		}
		fmt.Fprintf(w, "%s:3\r\nAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA:0\r\nbroken line\r\n", passwordSuffix)
	})

	breached, count, err := checker.Check(context.Background(), "password", 1)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if !breached || count != 3 {
		t.Fatalf("expected breached with count 3, got breached=%v count=%d", breached, count)
	}
	if got := atomic.LoadInt32(requests); got != 1 {
		t.Fatalf("requests: got %d, want 1", got)
	}
}

func TestCheckBelowMinimumCountIsAllowed(t *testing.T) {
	checker, _, _ := newTestChecker(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s:3\r\n", passwordSuffix)
	})

	breached, count, err := checker.Check(context.Background(), "password", 5)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if breached || count != 3 {
		t.Fatalf("count 3 below minimum 5 must not be breached: breached=%v count=%d", breached, count)
	}

	// A zero/negative minimum behaves as 1.
	breached, _, err = checker.Check(context.Background(), "password", 0)
	if err != nil {
		t.Fatalf("Check with zero minimum: %v", err)
	}
	if !breached {
		t.Fatal("count 3 must be breached at the default minimum 1")
	}
}

func TestCheckCleanPassword(t *testing.T) {
	checker, _, _ := newTestChecker(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "0000000000000000000000000000000000:9\r\n")
	})

	breached, count, err := checker.Check(context.Background(), "correct horse battery staple", 1)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if breached || count != 0 {
		t.Fatalf("a suffix absent from the range must not be breached: breached=%v count=%d", breached, count)
	}
}

func TestCheckCachesRangeResponses(t *testing.T) {
	checker, requests, now := newTestChecker(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s:3\r\n", passwordSuffix)
	})

	for i := 0; i < 3; i++ {
		if _, _, err := checker.Check(context.Background(), "password", 1); err != nil {
			t.Fatalf("Check %d: %v", i, err)
		}
	}
	if got := atomic.LoadInt32(requests); got != 1 {
		t.Fatalf("cached checks fetched %d times, want 1", got)
	}

	*now = now.Add(defaultTTL + time.Minute)
	if _, _, err := checker.Check(context.Background(), "password", 1); err != nil {
		t.Fatalf("Check after TTL: %v", err)
	}
	if got := atomic.LoadInt32(requests); got != 2 {
		t.Fatalf("expired cache must refetch, got %d requests", got)
	}
}

func TestCheckReturnsErrorWhenRangeUnavailable(t *testing.T) {
	available := false
	checker, requests, _ := newTestChecker(t, func(w http.ResponseWriter, r *http.Request) {
		if !available {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, "%s:3\r\n", passwordSuffix)
	})

	if _, _, err := checker.Check(context.Background(), "password", 1); err == nil {
		t.Fatal("a 500 answer must be reported as an error")
	}
	if got := atomic.LoadInt32(requests); got != 1 {
		t.Fatalf("requests: got %d, want 1", got)
	}

	// The failure was not cached: the next call fetches again and succeeds.
	available = true
	breached, _, err := checker.Check(context.Background(), "password", 1)
	if err != nil {
		t.Fatalf("retry after the failure: %v", err)
	}
	if !breached {
		t.Fatal("expected the retry to find the password")
	}
	if got := atomic.LoadInt32(requests); got != 2 {
		t.Fatalf("requests after retry: got %d, want 2", got)
	}
}

func TestCheckHonoursContextCancellation(t *testing.T) {
	checker, _, _ := newTestChecker(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		fmt.Fprintf(w, "%s:3\r\n", passwordSuffix)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, _, err := checker.Check(ctx, "password", 1); err == nil {
		t.Fatal("a cancelled context must surface as an error")
	}
}

func TestParseRangeIgnoresPaddingAndMalformedLines(t *testing.T) {
	suffixes, err := parseRange(strings.NewReader("ABCD:5\n\ngarbage\nEF01:0\n1234:not-a-number\nABCD:7\n"))
	if err != nil {
		t.Fatalf("parseRange: %v", err)
	}
	if len(suffixes) != 1 || suffixes["ABCD"] != 7 {
		t.Fatalf("unexpected suffixes: %v", suffixes)
	}
}
