package webhook

import (
	"context"
	"errors"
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
)

// isBlockedIP reports whether addr is non-public (loopback, private, link-local,
// CGNAT, multicast, unspecified/reserved or broadcast), normalizing IPv4-mapped IPv6
// addresses first.
func isBlockedIP(addr netip.Addr) bool {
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

func normalizeWebhookHost(host string) string {
	return strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
}

// webhookAllowPrivateHosts returns the explicitly allowlisted internal webhook hosts.
// Entries are exact hostnames/IPs or host:port pairs; wildcards and CIDRs are not
// accepted. The default (empty) blocks every non-public destination.
func webhookAllowPrivateHosts() []string {
	raw := strings.TrimSpace(os.Getenv("WEBHOOK_ALLOW_PRIVATE_HOSTS"))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if entry := strings.TrimSpace(part); entry != "" {
			out = append(out, entry)
		}
	}
	return out
}

func splitAllowlistEntry(entry string) (host, port string) {
	if h, p, err := net.SplitHostPort(entry); err == nil {
		return normalizeWebhookHost(h), p
	}
	if strings.HasPrefix(entry, "[") && strings.HasSuffix(entry, "]") {
		return normalizeWebhookHost(entry), ""
	}
	return normalizeWebhookHost(entry), ""
}

func allowlistedPrivateHost(host, port string) bool {
	host = normalizeWebhookHost(host)
	for _, entry := range webhookAllowPrivateHosts() {
		entryHost, entryPort := splitAllowlistEntry(entry)
		if entryHost != host {
			continue
		}
		if entryPort == "" || entryPort == port {
			return true
		}
	}
	return false
}

func webhookURLPort(parsed *url.URL) string {
	if port := parsed.Port(); port != "" {
		return port
	}
	if strings.EqualFold(parsed.Scheme, "https") {
		return "443"
	}
	return "80"
}

// validateWebhookURL rejects non-http(s) schemes, embedded credentials, localhost and
// literal IP addresses that fall into non-public ranges. DNS names are checked again for
// every resolved address immediately before dialing.
func validateWebhookURL(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return errors.New("invalid webhook URL")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("webhook URL must use http or https")
	}
	if parsed.User != nil {
		return errors.New("webhook URL must not contain credentials")
	}
	host := normalizeWebhookHost(parsed.Hostname())
	if host == "" {
		return errors.New("invalid webhook URL host")
	}
	port := webhookURLPort(parsed)
	allowed := allowlistedPrivateHost(host, port)
	if (host == "localhost" || strings.HasSuffix(host, ".localhost")) && !allowed {
		return errors.New("webhook URL host is not allowed")
	}
	if addr, parseErr := netip.ParseAddr(host); parseErr == nil && isBlockedIP(addr) && !allowed {
		return errors.New("webhook URL must not target a private, loopback, or link-local IP")
	}
	return nil
}

// newWebhookHTTPClient builds an HTTP client that forbids redirects, does not use proxy
// environment settings, and validates every resolved IP immediately before dialing. This
// blocks DNS rebinding and SSRF to loopback, private, link-local, CGNAT and metadata hosts.
func newWebhookHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			allowed := allowlistedPrivateHost(host, port)
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, errors.New("webhook host resolved to no addresses")
			}
			for _, ipAddr := range ips {
				parsed, ok := netip.AddrFromSlice(ipAddr.IP)
				if !ok || (isBlockedIP(parsed) && !allowed) {
					return nil, errors.New("webhook target IP is not allowed")
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("webhook redirects are not allowed")
		},
	}
}
