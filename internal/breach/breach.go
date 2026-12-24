// Package breach screens candidate passwords against the Have I Been Pwned Pwned
// Passwords range API using k-anonymity: only the first five hex characters of the
// password's SHA-1 digest leave the process, and the returned suffix list is compared
// locally. The list is not authoritative for a password that is absent — an empty answer
// means "not found in this corpus", not "safe".
package breach

import (
	"bufio"
	"context"
	"crypto/sha1" // #nosec G505 -- the HIBP range protocol is defined on SHA-1; only a five-character prefix is sent.
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// RangeURL is the Pwned Passwords range endpoint.
	RangeURL = "https://api.pwnedpasswords.com/range/"
	// prefixLength is the number of SHA-1 hex characters that leave the process.
	prefixLength = 5

	defaultTTL      = 15 * time.Minute
	maxCacheEntries = 512
	maxResponseSize = 1 << 20
	httpTimeout     = 5 * time.Second
)

// ErrBreachedPassword is returned (wrapped) when a candidate is found in the corpus at
// or above the configured count.
var ErrBreachedPassword = errors.New("this password has appeared in a data breach; choose another password")

type cacheEntry struct {
	suffixes  map[string]int
	fetchedAt time.Time
}

// Checker queries the range API and caches each prefix's suffix list for a short time.
// Results are in-process only: the prefix is not a secret, but there is no reason to
// share it between instances.
type Checker struct {
	client  *http.Client
	baseURL string
	ttl     time.Duration
	now     func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

// NewChecker returns a checker for the public Pwned Passwords API.
func NewChecker() *Checker {
	return &Checker{
		client:  &http.Client{Timeout: httpTimeout},
		baseURL: RangeURL,
		ttl:     defaultTTL,
		now:     time.Now,
		cache:   make(map[string]cacheEntry),
	}
}

// Check reports whether password appears at least minCount times in the breach corpus,
// and how many times it was observed. It returns an error only when the range could not
// be fetched; callers decide whether to fail open.
func (c *Checker) Check(ctx context.Context, password string, minCount int) (bool, int, error) {
	if minCount <= 0 {
		minCount = 1
	}

	digest := sha1.Sum([]byte(password)) // #nosec G401,G505 -- HIBP protocol; only the five-character prefix leaves the process.
	hash := strings.ToUpper(hex.EncodeToString(digest[:]))
	prefix, suffix := hash[:prefixLength], hash[prefixLength:]

	suffixes, err := c.rangeSuffixes(ctx, prefix)
	if err != nil {
		return false, 0, err
	}

	count := suffixes[suffix]
	return count > 0 && count >= minCount, count, nil
}

func (c *Checker) rangeSuffixes(ctx context.Context, prefix string) (map[string]int, error) {
	now := c.now()

	c.mu.Lock()
	if entry, ok := c.cache[prefix]; ok && now.Sub(entry.fetchedAt) < c.ttl {
		suffixes := entry.suffixes
		c.mu.Unlock()
		return suffixes, nil
	}
	c.mu.Unlock()

	url := strings.TrimRight(c.baseURL, "/") + "/" + prefix
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("breach check request: %w", err)
	}
	request.Header.Set("User-Agent", "golang-auth-api/breach-check")
	// Add-Padding asks HIBP to pad the answer so its size does not reveal the prefix.
	request.Header.Set("Add-Padding", "true")

	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("breach check request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("breach check returned HTTP %d", response.StatusCode)
	}

	suffixes, err := parseRange(io.LimitReader(response.Body, maxResponseSize))
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	if len(c.cache) >= maxCacheEntries {
		// Bound memory: the cache is a latency optimisation, so starting over is safe.
		c.cache = make(map[string]cacheEntry)
	}
	c.cache[prefix] = cacheEntry{suffixes: suffixes, fetchedAt: now}
	c.mu.Unlock()

	return suffixes, nil
}

// parseRange parses HIBP's "SUFFIX:COUNT" lines. Padded lines (count 0) and malformed
// lines are kept out of the result.
func parseRange(reader io.Reader) (map[string]int, error) {
	suffixes := make(map[string]int)
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		count, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || count <= 0 {
			continue
		}
		suffixes[strings.ToUpper(strings.TrimSpace(parts[0]))] = count
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read breach range: %w", err)
	}

	return suffixes, nil
}
