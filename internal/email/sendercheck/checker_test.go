package sendercheck

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

type fakeResolver struct {
	records map[string][]string
	errs    map[string]error
	lookups []string
}

func (f *fakeResolver) LookupTXT(_ context.Context, name string) ([]string, error) {
	f.lookups = append(f.lookups, name)
	if err, ok := f.errs[name]; ok {
		return nil, err
	}
	if records, ok := f.records[name]; ok {
		return records, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: name, IsNotFound: true}
}

func newFake(records map[string][]string) *fakeResolver {
	return &fakeResolver{records: records, errs: map[string]error{}}
}

func checkByName(report Report, name string) Check {
	for _, check := range report.Checks {
		if check.Name == name {
			return check
		}
	}
	return Check{}
}

func TestDomainOf(t *testing.T) {
	cases := map[string]struct {
		input string
		want  string
		err   bool
	}{
		"bare":             {"no-reply@example.com", "example.com", false},
		"display name":     {"Auth API <auth@example.com>", "example.com", false},
		"uppercase":        {"AUTH@EXAMPLE.COM", "example.com", false},
		"trailing dot":     {"auth@example.com.", "example.com", false},
		"missing at":       {"example.com", "", true},
		"empty":            {"", "", true},
		"no dot in domain": {"auth@localhost", "", true},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := DomainOf(testCase.input)
			if testCase.err {
				if err == nil {
					t.Fatalf("expected an error for %q, got %q", testCase.input, got)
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

func TestCheckHealthyDomain(t *testing.T) {
	resolver := newFake(map[string][]string{
		"example.com":                    {"v=spf1 include:_spf.example.net -all"},
		"default._domainkey.example.com": {"v=DKIM1; k=rsa; p=MIGf..."},
		"_dmarc.example.com":             {"v=DMARC1; p=reject; rua=mailto:dmarc@example.com"},
	})
	checker := NewCheckerWithResolver(resolver, []string{"default"})

	report := checker.Check(context.Background(), "Auth API <no-reply@example.com>")

	if report.Status != StatusPass {
		t.Fatalf("expected pass, got %s: %+v", report.Status, report.Checks)
	}
	if report.Domain != "example.com" {
		t.Fatalf("domain: got %q", report.Domain)
	}
	for _, name := range []string{"SPF", "DKIM", "DMARC"} {
		if got := checkByName(report, name); got.Status != StatusPass {
			t.Fatalf("%s: expected pass, got %s (%s)", name, got.Status, got.Detail)
		}
	}
}

func TestCheckMissingRecordsWarn(t *testing.T) {
	resolver := newFake(map[string][]string{})
	checker := NewCheckerWithResolver(resolver, []string{"default", "google"})

	report := checker.Check(context.Background(), "no-reply@example.com")

	if report.Status != StatusWarn {
		t.Fatalf("expected warn overall, got %s", report.Status)
	}
	if got := checkByName(report, "SPF"); got.Status != StatusWarn {
		t.Fatalf("SPF: expected warn, got %s", got.Status)
	}
	if got := checkByName(report, "DKIM"); got.Status != StatusWarn || !strings.Contains(got.Detail, "default, google") {
		t.Fatalf("DKIM: expected warn mentioning the probed selectors, got %+v", got)
	}
	if got := checkByName(report, "DMARC"); got.Status != StatusWarn {
		t.Fatalf("DMARC: expected warn, got %s", got.Status)
	}
}

func TestCheckMultipleSPFRecordsWarn(t *testing.T) {
	resolver := newFake(map[string][]string{
		"example.com": {
			"v=spf1 include:_spf.a.example -all",
			"v=spf1 include:_spf.b.example -all",
		},
	})
	checker := NewCheckerWithResolver(resolver, []string{"default"})

	report := checker.Check(context.Background(), "no-reply@example.com")

	spf := checkByName(report, "SPF")
	if spf.Status != StatusWarn {
		t.Fatalf("expected warn for two SPF records, got %s", spf.Status)
	}
	if len(spf.Records) != 2 {
		t.Fatalf("expected both records to be reported, got %v", spf.Records)
	}
}

func TestCheckDMARCPolicies(t *testing.T) {
	cases := map[string]struct {
		record string
		want   string
	}{
		"reject":     {"v=DMARC1; p=reject", StatusPass},
		"quarantine": {"v=DMARC1; p=quarantine", StatusPass},
		"none":       {"v=DMARC1; p=none; rua=mailto:x@example.com", StatusWarn},
		"no policy":  {"v=DMARC1; rua=mailto:x@example.com", StatusWarn},
	}

	for name, testCase := range cases {
		t.Run(name, func(t *testing.T) {
			resolver := newFake(map[string][]string{
				"example.com":        {"v=spf1 -all"},
				"_dmarc.example.com": {testCase.record},
			})
			checker := NewCheckerWithResolver(resolver, []string{"default"})

			report := checker.Check(context.Background(), "no-reply@example.com")

			if got := checkByName(report, "DMARC"); got.Status != testCase.want {
				t.Fatalf("got %s (%s), want %s", got.Status, got.Detail, testCase.want)
			}
		})
	}
}

func TestCheckDKIMSelectorProbing(t *testing.T) {
	resolver := newFake(map[string][]string{
		"example.com":                      {"v=spf1 -all"},
		"selector1._domainkey.example.com": {"v=DKIM1; p=MIGf..."},
		"_dmarc.example.com":               {"v=DMARC1; p=reject"},
	})
	checker := NewCheckerWithResolver(resolver, []string{"default", "selector1"})

	report := checker.Check(context.Background(), "no-reply@example.com")

	dkim := checkByName(report, "DKIM")
	if dkim.Status != StatusPass {
		t.Fatalf("expected DKIM pass after probing selector1, got %+v", dkim)
	}
	if !strings.Contains(dkim.Detail, "DKIM") && len(dkim.Records) == 0 {
		t.Fatalf("expected the found record, got %+v", dkim)
	}
}

func TestCheckLookupFailure(t *testing.T) {
	resolver := newFake(map[string][]string{})
	resolver.errs["example.com"] = errors.New("network unreachable")
	resolver.errs["_dmarc.example.com"] = errors.New("network unreachable")
	checker := NewCheckerWithResolver(resolver, []string{"default"})

	report := checker.Check(context.Background(), "no-reply@example.com")

	if report.Status != StatusFail {
		t.Fatalf("expected fail when lookups error, got %s", report.Status)
	}
	if got := checkByName(report, "SPF"); got.Status != StatusFail {
		t.Fatalf("SPF: expected fail, got %s", got.Status)
	}
}

func TestCheckInvalidAddress(t *testing.T) {
	checker := NewCheckerWithResolver(newFake(nil), nil)

	report := checker.Check(context.Background(), "not-an-address")

	if report.Status != StatusFail {
		t.Fatalf("expected fail, got %s", report.Status)
	}
	if len(report.Checks) != 1 || report.Checks[0].Name != "address" {
		t.Fatalf("expected a single address check, got %+v", report.Checks)
	}
}

func TestReportAge(t *testing.T) {
	now := time.Now().UTC()

	if ReportAge(now.Add(-30*time.Minute), now) {
		t.Fatal("a report from 30 minutes ago is still fresh")
	}
	if !ReportAge(now.Add(-2*time.Hour), now) {
		t.Fatal("a report from two hours ago is stale")
	}
}
