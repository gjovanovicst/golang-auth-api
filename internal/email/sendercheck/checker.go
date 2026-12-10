// Package sendercheck verifies that the domain an application sends mail from is
// allowed to do so: SPF, DKIM and DMARC records are looked up through a small
// interface so the checks are unit-testable without touching DNS.
package sendercheck

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"strings"
	"time"
)

// Status values reported per check and for the overall report.
const (
	StatusPass = "pass"
	StatusWarn = "warn"
	StatusFail = "fail"
)

// CacheTTL is how long a stored report is considered fresh. The GUI reuses a report
// younger than this unless the operator asks for a refresh.
const CacheTTL = time.Hour

// DefaultTimeout bounds a single check, all three records included.
const DefaultTimeout = 3 * time.Second

// Selectors are the DKIM selectors probed when the configuration does not name one.
// Providers publish their own (Google "google", Microsoft "selector1"/"selector2",
// SendGrid "s1"/"s2"), so a "not found" result is a warning, never a failure.
var Selectors = []string{"default", "google", "selector1", "selector2", "s1", "s2", "k1", "mail"}

// Resolver is the slice of net.Resolver the checker needs. *net.Resolver satisfies it.
type Resolver interface {
	LookupTXT(ctx context.Context, name string) ([]string, error)
}

// Check is one verification result.
type Check struct {
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Detail  string   `json:"detail"`
	Records []string `json:"records,omitempty"`
}

// Report is the outcome for one From address.
type Report struct {
	FromAddress string    `json:"from_address"`
	Domain      string    `json:"domain"`
	Status      string    `json:"status"`
	CheckedAt   time.Time `json:"checked_at"`
	Checks      []Check   `json:"checks"`
}

// Checker performs the DNS lookups.
type Checker struct {
	resolver  Resolver
	timeout   time.Duration
	selectors []string
}

// NewChecker returns a checker backed by the system resolver.
func NewChecker() *Checker {
	return NewCheckerWithResolver(net.DefaultResolver, Selectors)
}

// NewCheckerWithResolver is used by the tests and by callers with a custom resolver.
func NewCheckerWithResolver(resolver Resolver, selectors []string) *Checker {
	if len(selectors) == 0 {
		selectors = Selectors
	}
	return &Checker{resolver: resolver, timeout: DefaultTimeout, selectors: selectors}
}

// WithTimeout overrides the per-check timeout.
func (c *Checker) WithTimeout(timeout time.Duration) *Checker {
	if timeout > 0 {
		c.timeout = timeout
	}
	return c
}

// ReportAge reports whether a stored report is older than CacheTTL.
func ReportAge(checkedAt, now time.Time) bool {
	return now.Sub(checkedAt) > CacheTTL
}

// Check runs SPF, DKIM and DMARC lookups for the domain of fromAddress.
func (c *Checker) Check(ctx context.Context, fromAddress string) Report {
	domain, err := DomainOf(fromAddress)
	report := Report{
		FromAddress: fromAddress,
		CheckedAt:   time.Now().UTC(),
	}
	if err != nil {
		report.Status = StatusFail
		report.Checks = []Check{{Name: "address", Status: StatusFail, Detail: err.Error()}}
		return report
	}
	report.Domain = domain

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	report.Checks = []Check{
		c.checkSPF(ctx, domain),
		c.checkDKIM(ctx, domain),
		c.checkDMARC(ctx, domain),
	}
	report.Status = aggregate(report.Checks)

	return report
}

// DomainOf extracts the domain from a From address, accepting either a bare address
// or the "Name <address>" form.
func DomainOf(fromAddress string) (string, error) {
	raw := strings.TrimSpace(fromAddress)
	if raw == "" {
		return "", fmt.Errorf("no From address configured")
	}

	address := raw
	if parsed, err := mail.ParseAddress(raw); err == nil {
		address = parsed.Address
	}

	at := strings.LastIndex(address, "@")
	if at < 0 || at == len(address)-1 {
		return "", fmt.Errorf("%q is not an email address", raw)
	}

	domain := strings.TrimSuffix(strings.ToLower(address[at+1:]), ".")
	if !strings.Contains(domain, ".") {
		return "", fmt.Errorf("%q has no usable domain", raw)
	}
	return domain, nil
}

func (c *Checker) lookupTXT(ctx context.Context, name string) ([]string, error) {
	records, err := c.resolver.LookupTXT(ctx, name)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return nil, nil
		}
		return nil, err
	}
	return records, nil
}

func (c *Checker) checkSPF(ctx context.Context, domain string) Check {
	check := Check{Name: "SPF"}
	records, err := c.lookupTXT(ctx, domain)
	if err != nil {
		check.Status = StatusFail
		check.Detail = "lookup failed: " + err.Error()
		return check
	}

	var spf []string
	for _, record := range records {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(record)), "v=spf1") {
			spf = append(spf, record)
		}
	}

	check.Records = spf
	switch len(spf) {
	case 0:
		check.Status = StatusWarn
		check.Detail = "no SPF record; receivers cannot tell which servers may send for this domain"
	case 1:
		check.Status = StatusPass
		check.Detail = "SPF record found"
	default:
		check.Status = StatusWarn
		check.Detail = fmt.Sprintf("%d SPF records; receivers must treat multiple records as permerror", len(spf))
	}
	return check
}

func (c *Checker) checkDKIM(ctx context.Context, domain string) Check {
	check := Check{Name: "DKIM"}

	var found []string
	var lastErr error
	for _, selector := range c.selectors {
		records, err := c.lookupTXT(ctx, selector+"._domainkey."+domain)
		if err != nil {
			lastErr = err
			continue
		}
		for _, record := range records {
			lowered := strings.ToLower(record)
			if strings.Contains(lowered, "v=dkim1") || strings.Contains(lowered, "p=") {
				found = append(found, selector+": "+record)
			}
		}
		if len(found) > 0 {
			break
		}
	}

	if len(found) > 0 {
		check.Status = StatusPass
		check.Detail = "DKIM key published"
		check.Records = found
		return check
	}

	check.Status = StatusWarn
	if lastErr != nil {
		check.Detail = "no DKIM record for the common selectors; the last lookup failed: " + lastErr.Error()
	} else {
		check.Detail = "no DKIM record for the common selectors (" + strings.Join(c.selectors, ", ") + "); if you use a custom selector, publish it before relying on DKIM"
	}
	return check
}

func (c *Checker) checkDMARC(ctx context.Context, domain string) Check {
	check := Check{Name: "DMARC"}
	records, err := c.lookupTXT(ctx, "_dmarc."+domain)
	if err != nil {
		check.Status = StatusFail
		check.Detail = "lookup failed: " + err.Error()
		return check
	}

	var dmarc string
	for _, record := range records {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(record)), "v=dmarc1") {
			dmarc = record
			break
		}
	}
	if dmarc == "" {
		check.Status = StatusWarn
		check.Detail = "no DMARC record; add one so receivers know what to do with failing mail"
		return check
	}

	check.Records = []string{dmarc}
	policy := dmarcPolicy(dmarc)
	switch policy {
	case "reject", "quarantine":
		check.Status = StatusPass
		check.Detail = "DMARC policy " + policy
	case "none":
		check.Status = StatusWarn
		check.Detail = "DMARC policy is none: reports arrive, but failing mail is still delivered"
	default:
		check.Status = StatusWarn
		check.Detail = "DMARC record found without a usable p= policy"
	}
	return check
}

// dmarcPolicy extracts the p= tag from a DMARC record.
func dmarcPolicy(record string) string {
	for _, tag := range strings.Split(record, ";") {
		tag = strings.TrimSpace(tag)
		if strings.HasPrefix(strings.ToLower(tag), "p=") {
			return strings.ToLower(strings.TrimSpace(tag[2:]))
		}
	}
	return ""
}

// aggregate combines per-check statuses: any fail wins, then any warn.
func aggregate(checks []Check) string {
	status := StatusPass
	for _, check := range checks {
		switch check.Status {
		case StatusFail:
			return StatusFail
		case StatusWarn:
			status = StatusWarn
		}
	}
	return status
}
