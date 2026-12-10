package authapi

import (
	"sync"
	"time"
)

// Tokens is the pair the API issues. ExpiresAt is best-effort: it is filled from the
// access token's exp claim when the token is a JWT, otherwise left zero.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

// Valid reports whether the access token is present and not obviously expired. A small
// leeway keeps callers from racing the clock; the API is still the authority.
func (t Tokens) Valid() bool {
	if t.AccessToken == "" {
		return false
	}
	if t.ExpiresAt.IsZero() {
		return true
	}
	return time.Now().Add(30 * time.Second).Before(t.ExpiresAt)
}

// TokenStore holds the current tokens. Implement it to persist them (a file, a database,
// a keyring); MemoryTokenStore is the default.
type TokenStore interface {
	Load() (Tokens, bool)
	Save(Tokens)
	Clear()
}

// MemoryTokenStore keeps tokens in memory behind a mutex.
type MemoryTokenStore struct {
	mu     sync.RWMutex
	tokens Tokens
	set    bool
}

// NewMemoryTokenStore returns an empty in-memory store.
func NewMemoryTokenStore() *MemoryTokenStore {
	return &MemoryTokenStore{}
}

// Load returns the current tokens, if any.
func (s *MemoryTokenStore) Load() (Tokens, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.tokens, s.set
}

// Save replaces the stored tokens.
func (s *MemoryTokenStore) Save(tokens Tokens) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = tokens
	s.set = true
}

// Clear forgets the stored tokens.
func (s *MemoryTokenStore) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens = Tokens{}
	s.set = false
}
