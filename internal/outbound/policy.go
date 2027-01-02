// Package outbound holds the address policy for HTTP requests to destinations that an
// administrator configures, such as webhook receivers and SCIM targets.
//
// Loopback, private, link-local, CGNAT and metadata addresses are refused, both when a URL is
// saved and for every resolved address immediately before dialling. Redirects and proxies are
// never used.
package outbound

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

var (
	cgnatPrefix       = netip.MustParsePrefix("100.64.0.0/10")
	zeroNetwork       = netip.MustParsePrefix("0.0.0.0/8")
	broadcastIPv4Addr = netip.MustParseAddr("255.255.255.255")

	// ErrAddressNotAllowed is returned while dialling when a destination resolves to an
	// address that the policy refuses.
	ErrAddressNotAllowed = errors.New("target IP is not allowed")
)

// Policy is the address policy of one kind of destination.
type Policy struct {
	// Name starts the error messages, for example "webhook".
	Name string
	// AllowHostsEnv names the environment variable with trusted internal destinations: exact
	// hosts or host:port entries, separated by commas. Wildcards and CIDRs are not supported.
	// Empty blocks every non-public destination.
	AllowHostsEnv string
	// RequireHTTPS refuses http, except for the destinations in AllowHostsEnv.
	RequireHTTPS bool
}

// IsBlockedIP reports whether addr is non-public (loopback, private, link-local, CGNAT,
// multicast, unspecified/reserved or broadcast), normalizing IPv4-mapped IPv6 addresses first.
func IsBlockedIP(addr netip.Addr) bool {
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		cgnatPrefix.Contains(addr) ||
		(addr.Is4() && (zeroNetwork.Contains(addr) || addr == broadcastIPv4Addr))
}

// NormalizeHost returns host in lower case, without IPv6 brackets and a trailing dot.
func NormalizeHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
}

// Port returns the port of a URL, or the default port of its scheme.
func Port(parsed *url.URL) string {
	if port := parsed.Port(); port != "" {
		return port
	}
	if strings.EqualFold(parsed.Scheme, "https") {
		return "443"
	}
	return "80"
}

func (p Policy) allowlisted(host, port string) bool {
	if p.AllowHostsEnv == "" {
		return false
	}
	host = NormalizeHost(host)
	for _, part := range strings.Split(os.Getenv(p.AllowHostsEnv), ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		entryHost, entryPort := entry, ""
		if splitHost, splitPort, err := net.SplitHostPort(entry); err == nil {
			entryHost, entryPort = splitHost, splitPort
		}
		if NormalizeHost(entryHost) == host && (entryPort == "" || entryPort == port) {
			return true
		}
	}
	return false
}

// ValidateURL rejects schemes other than http(s), embedded credentials, localhost and literal
// IP addresses in non-public ranges. DNS names are checked again by Client for every resolved
// address immediately before dialling.
func (p Policy) ValidateURL(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return fmt.Errorf("invalid %s URL", p.Name)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("%s URL must use http or https", p.Name)
	}
	if parsed.User != nil {
		return fmt.Errorf("%s URL must not contain credentials", p.Name)
	}
	host := NormalizeHost(parsed.Hostname())
	if host == "" {
		return fmt.Errorf("invalid %s URL host", p.Name)
	}
	if p.allowlisted(host, Port(parsed)) {
		return nil
	}
	if p.RequireHTTPS && parsed.Scheme != "https" {
		return fmt.Errorf("%s URL must use https", p.Name)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("%s URL host is not allowed", p.Name)
	}
	if addr, parseErr := netip.ParseAddr(host); parseErr == nil && IsBlockedIP(addr) {
		return fmt.Errorf("%s URL must not target a private, loopback, or link-local IP", p.Name)
	}
	return nil
}

// Client builds an HTTP client that forbids redirects, ignores proxy environment settings and
// validates every resolved IP immediately before dialling. This blocks DNS rebinding and SSRF.
func (p Policy) Client(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			allowed := p.allowlisted(host, port)
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("%s host resolved to no addresses", p.Name)
			}
			for _, ipAddr := range ips {
				parsed, ok := netip.AddrFromSlice(ipAddr.IP)
				if !ok || (IsBlockedIP(parsed) && !allowed) {
					return nil, fmt.Errorf("%s %w", p.Name, ErrAddressNotAllowed)
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("%s redirects are not allowed", p.Name)
		},
	}
}
