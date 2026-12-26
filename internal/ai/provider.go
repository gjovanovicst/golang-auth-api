package ai

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultOpenAIBaseURL    = "https://api.openai.com/v1"
	defaultAnthropicBaseURL = "https://api.anthropic.com/v1"
	defaultAnthropicVersion = "2023-06-01"
)

// NormalizeProviderConfig fills provider defaults and validates required settings. It
// returns a non-fatal warning for plain HTTP to a local/private provider (useful for
// Ollama/LM Studio) and an error for unusable configurations.
func NormalizeProviderConfig(cfg ProviderConfig) (ProviderConfig, string, error) {
	cfg.Provider = strings.ToLower(strings.TrimSpace(cfg.Provider))
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	cfg.APIVersion = strings.TrimSpace(cfg.APIVersion)

	if cfg.Provider == "" {
		return cfg, "", errors.New("AI provider is not configured")
	}
	if cfg.Provider != "openai-compatible" && cfg.Provider != "anthropic" {
		return cfg, "", fmt.Errorf("unsupported AI provider %q (use openai-compatible or anthropic)", cfg.Provider)
	}
	if cfg.BaseURL == "" {
		if cfg.Provider == "anthropic" {
			cfg.BaseURL = defaultAnthropicBaseURL
		} else {
			cfg.BaseURL = defaultOpenAIBaseURL
		}
	}
	if cfg.Model == "" {
		return cfg, "", errors.New("AI model is not configured")
	}
	warning, err := ValidateBaseURL(cfg.BaseURL)
	if err != nil {
		return cfg, "", err
	}
	if cfg.APIKey == "" && requiresAPIKey(cfg) {
		return cfg, warning, errors.New("AI API key is required for this provider")
	}
	return cfg, warning, nil
}

// NewProvider builds the adapter for the resolved provider config.
func NewProvider(cfg ProviderConfig) (Provider, error) {
	normalized, _, err := NormalizeProviderConfig(cfg)
	if err != nil {
		return nil, err
	}
	client := newProviderHTTPClient(normalized.BaseURL, normalized.Timeout())
	switch normalized.Provider {
	case "anthropic":
		return &anthropicProvider{cfg: normalized, client: client}, nil
	default:
		return &openAIProvider{cfg: normalized, client: client}, nil
	}
}

// ValidateBaseURL enforces https unless the provider is on loopback/private network, in
// which case plain http is allowed with a warning. Userinfo in the URL is rejected.
func ValidateBaseURL(raw string) (warning string, err error) {
	parsed, parseErr := url.Parse(strings.TrimSpace(raw))
	if parseErr != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", errors.New("AI base URL must be an absolute http(s) URL")
	}
	if parsed.User != nil {
		return "", errors.New("AI base URL must not contain credentials")
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", errors.New("AI base URL must use https")
	}
	if parsed.Scheme == "http" {
		if !IsLocalHostname(parsed.Hostname()) {
			return "", errors.New("AI base URL must use https (plain http is allowed only for loopback or private hosts)")
		}
		return "Using plain HTTP to a local/private AI provider; traffic is unencrypted.", nil
	}
	return "", nil
}

// IsLocalHostname reports whether a hostname is loopback or a private IP literal.
func IsLocalHostname(hostname string) bool {
	host := strings.ToLower(strings.Trim(hostname, "[]"))
	if host == "localhost" || host == "::1" || host == "0:0:0:0:0:0:0:1" {
		return true
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified()
}

// requiresAPIKey reports whether an empty key makes the provider unusable. Local
// OpenAI-compatible servers (Ollama/LM Studio) may run without a key.
func requiresAPIKey(cfg ProviderConfig) bool {
	if cfg.Provider == "anthropic" {
		return true
	}
	if cfg.APIVersion != "" {
		return true
	}
	parsed, err := url.Parse(cfg.BaseURL)
	if err == nil && parsed.Scheme == "http" && IsLocalHostname(parsed.Hostname()) {
		return false
	}
	return true
}

func newProviderHTTPClient(baseURL string, timeout time.Duration) *http.Client {
	parsed, _ := url.Parse(baseURL)
	baseHost := ""
	if parsed != nil {
		baseHost = parsed.Hostname()
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many AI provider redirects")
			}
			if baseHost != "" && !strings.EqualFold(req.URL.Hostname(), baseHost) {
				return errors.New("AI provider redirect to a different host is not allowed")
			}
			return nil
		},
	}
}
