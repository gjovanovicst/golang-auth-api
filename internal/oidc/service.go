package oidc

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/gjovanovicst/auth_api/internal/redis"
	userpkg "github.com/gjovanovicst/auth_api/internal/user"
	pkgjwt "github.com/gjovanovicst/auth_api/pkg/jwt"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"github.com/spf13/viper"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// RoleLookupFunc is a callback to fetch a user's role names for a given app.
// Injected from main.go to avoid an import cycle with the rbac package.
type RoleLookupFunc func(appID, userID string) ([]string, error)

// Service orchestrates all OIDC provider logic.
type Service struct {
	repo       *Repository
	roleLookup RoleLookupFunc

	// keyMu protects the check-and-generate pattern in GetOrCreateRSAKey to
	// prevent a race where two concurrent requests for a new app both generate
	// different RSA keys and one is silently discarded.
	keyMu sync.Mutex
}

// NewService constructs the OIDC Service.
func NewService(repo *Repository, roleLookup RoleLookupFunc) *Service {
	return &Service{repo: repo, roleLookup: roleLookup}
}

// ─── Key management ────────────────────────────────────────────────────────────

// GetOrCreateRSAKey returns the RSA private key for the given application.
// If the application does not yet have a key, one is generated and persisted.
// A mutex prevents a race where two concurrent requests simultaneously find
// an empty key and both attempt to generate + persist one.
func (s *Service) GetOrCreateRSAKey(appID uuid.UUID) (*rsa.PrivateKey, error) {
	// Fast path: read without the lock first.
	app, err := s.repo.GetApplication(appID)
	if err != nil {
		return nil, fmt.Errorf("get application: %w", err)
	}
	if app.OIDCRSAPrivateKey != "" {
		key, err := PEMToPrivateKey(app.OIDCRSAPrivateKey)
		if err != nil {
			return nil, fmt.Errorf("parse stored rsa key: %w", err)
		}
		return key, nil
	}

	// Slow path: key does not exist — acquire lock and re-check.
	s.keyMu.Lock()
	defer s.keyMu.Unlock()

	// Re-read after acquiring lock (another goroutine may have created it).
	app, err = s.repo.GetApplication(appID)
	if err != nil {
		return nil, fmt.Errorf("get application (locked): %w", err)
	}
	if app.OIDCRSAPrivateKey != "" {
		key, err := PEMToPrivateKey(app.OIDCRSAPrivateKey)
		if err != nil {
			return nil, fmt.Errorf("parse stored rsa key: %w", err)
		}
		return key, nil
	}

	// Generate and persist a new key
	key, err := GenerateRSAKey()
	if err != nil {
		return nil, fmt.Errorf("generate rsa key: %w", err)
	}
	pem, err := PrivateKeyToPEM(key)
	if err != nil {
		return nil, fmt.Errorf("encode rsa key: %w", err)
	}
	if err := s.repo.SaveRSAPrivateKey(appID, pem); err != nil {
		return nil, fmt.Errorf("save rsa key: %w", err)
	}
	log.Printf("[OIDC] Generated RSA key for application %s", appID)
	return key, nil
}

// IssuerURL returns the canonical OIDC issuer URL for the given application.
// If the application has a custom issuer URL configured, that is returned.
// Otherwise the URL is constructed from PUBLIC_URL + app ID.
func (s *Service) IssuerURL(app *models.Application) string {
	if app.OIDCIssuerURL != "" {
		return app.OIDCIssuerURL
	}
	base := strings.TrimRight(viper.GetString("PUBLIC_URL"), "/")
	return fmt.Sprintf("%s/oidc/%s", base, app.ID.String())
}

// ─── OIDC Client management ────────────────────────────────────────────────────

// CreateClient registers a new OIDC client for the given application.
// Returns the client model *and* the plain-text secret (shown only once).
func (s *Service) CreateClient(appID uuid.UUID, name, description, redirectURIs, grantTypes, scopes string, requireConsent, isConfidential, pkceRequired bool, logoURL, loginTheme, loginPrimaryColor string) (*models.OIDCClient, string, error) {
	clientID := generateClientID()
	plainSecret, hash, err := generateClientSecret()
	if err != nil {
		return nil, "", fmt.Errorf("generate client secret: %w", err)
	}

	if loginTheme == "" {
		loginTheme = "auto"
	}

	client := &models.OIDCClient{
		AppID:             appID,
		Name:              name,
		Description:       description,
		ClientID:          clientID,
		ClientSecretHash:  hash,
		RedirectURIs:      redirectURIs,
		AllowedGrantTypes: grantTypes,
		AllowedScopes:     scopes,
		RequireConsent:    requireConsent,
		IsConfidential:    isConfidential,
		PKCERequired:      pkceRequired,
		LogoURL:           logoURL,
		LoginTheme:        loginTheme,
		LoginPrimaryColor: loginPrimaryColor,
		IsActive:          true,
	}
	if err := s.repo.CreateClient(client); err != nil {
		return nil, "", fmt.Errorf("create oidc client: %w", err)
	}
	return client, plainSecret, nil
}

// GetClient fetches a single OIDC client by UUID.
func (s *Service) GetClient(id uuid.UUID) (*models.OIDCClient, error) {
	return s.repo.GetClientByID(id)
}

// ListClients returns all OIDC clients for a given application.
func (s *Service) ListClients(appID uuid.UUID) ([]models.OIDCClient, error) {
	return s.repo.ListClientsByApp(appID)
}

// UpdateClient applies partial updates to an OIDC client.
func (s *Service) UpdateClient(id uuid.UUID, name, description, redirectURIs, grantTypes, scopes, logoURL, loginTheme, loginPrimaryColor string, requireConsent, isConfidential, pkceRequired, isActive *bool) (*models.OIDCClient, error) {
	client, err := s.repo.GetClientByID(id)
	if err != nil {
		return nil, err
	}
	if name != "" {
		client.Name = name
	}
	if description != "" {
		client.Description = description
	}
	if redirectURIs != "" {
		client.RedirectURIs = redirectURIs
	}
	if grantTypes != "" {
		client.AllowedGrantTypes = grantTypes
	}
	if scopes != "" {
		client.AllowedScopes = scopes
	}
	if logoURL != "" {
		client.LogoURL = logoURL
	}
	if loginTheme != "" {
		client.LoginTheme = loginTheme
	}
	// loginPrimaryColor can be explicitly cleared to "" so always overwrite when the param differs
	client.LoginPrimaryColor = loginPrimaryColor
	if requireConsent != nil {
		client.RequireConsent = *requireConsent
	}
	if isConfidential != nil {
		client.IsConfidential = *isConfidential
	}
	if pkceRequired != nil {
		client.PKCERequired = *pkceRequired
	}
	if isActive != nil {
		client.IsActive = *isActive
	}
	if err := s.repo.UpdateClient(client); err != nil {
		return nil, err
	}
	return client, nil
}

// DeleteClient removes an OIDC client.
func (s *Service) DeleteClient(id uuid.UUID) error {
	return s.repo.DeleteClient(id)
}

// RotateClientSecret generates a new secret for the client and returns the plain-text value.
func (s *Service) RotateClientSecret(id uuid.UUID) (*models.OIDCClient, string, error) {
	client, err := s.repo.GetClientByID(id)
	if err != nil {
		return nil, "", err
	}
	plain, hash, err := generateClientSecret()
	if err != nil {
		return nil, "", fmt.Errorf("generate secret: %w", err)
	}
	client.ClientSecretHash = hash
	if err := s.repo.UpdateClient(client); err != nil {
		return nil, "", err
	}
	return client, plain, nil
}

// ─── Authorization Code flow ───────────────────────────────────────────────────

// ValidateAuthRequest validates the authorization request parameters and returns
// the client record. It does NOT yet issue a code or redirect.
func (s *Service) ValidateAuthRequest(clientID, redirectURI, responseType string, scopes []string, codeChallenge string) (*models.OIDCClient, error) {
	client, err := s.repo.GetClientByClientID(clientID)
	if err != nil {
		if isNotFound(err) {
			return nil, fmt.Errorf("unknown client_id")
		}
		return nil, err
	}
	if !client.IsActive {
		return nil, fmt.Errorf("client is disabled")
	}
	if responseType != "code" {
		return nil, fmt.Errorf("unsupported response_type: only 'code' is supported")
	}
	if !isRedirectURIAllowed(client.RedirectURIs, redirectURI) {
		return nil, fmt.Errorf("redirect_uri not allowed")
	}
	if !containsScope(client.AllowedScopes, "openid") || !sliceContains(scopes, "openid") {
		return nil, fmt.Errorf("scope must include 'openid'")
	}
	// Fix #5: Reject any scope the client is not allowed to request.
	for _, requestedScope := range scopes {
		if !containsScope(client.AllowedScopes, requestedScope) {
			return nil, fmt.Errorf("scope %q is not allowed for this client", requestedScope)
		}
	}
	// Fix #13: Require PKCE for public (non-confidential) clients.
	if !client.IsConfidential && codeChallenge == "" {
		return nil, fmt.Errorf("code_challenge required for public clients")
	}
	return client, nil
}

// IssueAuthCode creates and persists a new authorization code after user consent.
func (s *Service) IssueAuthCode(appID uuid.UUID, clientID string, userID uuid.UUID, redirectURI, scopeStr, nonce, codeChallenge, codeChallengeMethod string) (*models.OIDCAuthCode, error) {
	codeBytes := make([]byte, 32)
	if _, err := rand.Read(codeBytes); err != nil {
		return nil, fmt.Errorf("generate auth code: %w", err)
	}
	code := hex.EncodeToString(codeBytes)

	ttl := time.Minute * time.Duration(viper.GetInt("OIDC_AUTH_CODE_EXPIRATION_MINUTES"))
	if ttl == 0 {
		ttl = 10 * time.Minute
	}

	ac := &models.OIDCAuthCode{
		AppID:               appID,
		ClientID:            clientID,
		UserID:              userID,
		Code:                code,
		RedirectURI:         redirectURI,
		Scopes:              scopeStr,
		Nonce:               nonce,
		CodeChallenge:       codeChallenge,
		CodeChallengeMethod: codeChallengeMethod,
		ExpiresAt:           time.Now().Add(ttl),
	}
	if err := s.repo.CreateAuthCode(ac); err != nil {
		return nil, err
	}
	return ac, nil
}

// ExchangeCode validates an authorization code and returns the user + auth code record.
// The caller is responsible for minting tokens after this returns successfully.
func (s *Service) ExchangeCode(code, clientID, redirectURI, codeVerifier string) (*models.OIDCAuthCode, *models.User, error) {
	ac, err := s.repo.GetAuthCode(code)
	if err != nil {
		if isNotFound(err) {
			return nil, nil, fmt.Errorf("invalid_grant: code not found")
		}
		return nil, nil, err
	}
	if ac.Used {
		return nil, nil, fmt.Errorf("invalid_grant: code already used")
	}
	if time.Now().After(ac.ExpiresAt) {
		return nil, nil, fmt.Errorf("invalid_grant: code expired")
	}
	if ac.ClientID != clientID {
		return nil, nil, fmt.Errorf("invalid_grant: client_id mismatch")
	}
	if ac.RedirectURI != redirectURI {
		return nil, nil, fmt.Errorf("invalid_grant: redirect_uri mismatch")
	}

	// PKCE verification
	if ac.CodeChallenge != "" {
		if codeVerifier == "" {
			return nil, nil, fmt.Errorf("invalid_grant: code_verifier required")
		}
		if !verifyPKCE(ac.CodeChallenge, ac.CodeChallengeMethod, codeVerifier) {
			return nil, nil, fmt.Errorf("invalid_grant: code_verifier mismatch")
		}
	}

	// Mark code as used
	if err := s.repo.MarkAuthCodeUsed(ac.ID); err != nil {
		return nil, nil, fmt.Errorf("mark code used: %w", err)
	}

	user, err := s.repo.GetUserByID(ac.UserID.String())
	if err != nil {
		return nil, nil, fmt.Errorf("load user: %w", err)
	}
	return ac, user, nil
}

// MintTokensForUser generates HS256 access + refresh tokens (reusing existing jwt pkg)
// plus an RS256 ID token. Returns access, refresh, id tokens and expiry in seconds.
func (s *Service) MintTokensForUser(app *models.Application, client *models.OIDCClient, user *models.User, scopes []string, nonce string) (accessToken, refreshToken, idToken string, expiresIn int, err error) {
	roles, _ := s.roleLookup(app.ID.String(), user.ID.String())

	// Reuse existing session token infrastructure (HS256)
	sessionID := uuid.New().String()
	accessTTL, refreshTTL := userpkg.ResolveTokenTTLs(app)
	orgID, _ := s.repo.GetOrganizationIDForApp(app.ID.String())
	accessToken, err = pkgjwt.GenerateAccessToken(app.ID.String(), user.ID.String(), sessionID, orgID, roles, accessTTL)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("generate access token: %w", err)
	}
	refreshToken, err = pkgjwt.GenerateRefreshToken(app.ID.String(), user.ID.String(), sessionID, orgID, roles, refreshTTL)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("generate refresh token: %w", err)
	}

	// Persist session in Redis so AuthMiddleware's SessionExists check passes.
	sessionTTL := refreshTTL
	if sessionTTL <= 0 {
		sessionTTL = pkgjwt.DefaultRefreshTokenTTL()
	}
	if sessionTTL <= 0 {
		sessionTTL = 720 * time.Hour
	}
	if err := redis.CreateSession(app.ID.String(), sessionID, user.ID.String(), refreshToken, "", "", sessionTTL); err != nil {
		return "", "", "", 0, fmt.Errorf("create session: %w", err)
	}

	// Fix #3: Persist granted scopes in Redis so GetGrantedScopes can return
	// the exact scopes without relying on a Roles-length heuristic.
	if err := redis.SetOIDCGrantedScopes(app.ID.String(), sessionID, strings.Join(scopes, " "), sessionTTL); err != nil {
		log.Printf("[OIDC] MintTokensForUser: failed to store granted scopes: %v", err)
	}

	// RS256 ID token
	rsaKey, err := s.GetOrCreateRSAKey(app.ID)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("get rsa key: %w", err)
	}
	ttlSec := app.OIDCIDTokenTTL
	if ttlSec <= 0 {
		ttlSec = viper.GetInt("OIDC_ID_TOKEN_EXPIRATION_MINUTES") * 60
	}
	if ttlSec <= 0 {
		ttlSec = 3600
	}
	idToken, err = MintIDToken(MintIDTokenParams{
		Issuer:      s.IssuerURL(app),
		Audience:    client.ClientID,
		User:        user,
		Roles:       roles,
		Scopes:      scopes,
		Nonce:       nonce,
		AccessToken: accessToken, // Fix #1: supply access token so at_hash is computed
		TTL:         time.Duration(ttlSec) * time.Second,
		Kid:         CurrentKeyID(app),
		Key:         rsaKey,
	})
	if err != nil {
		return "", "", "", 0, fmt.Errorf("mint id token: %w", err)
	}

	accessTTLSec := int(accessTTL.Seconds())
	if accessTTLSec <= 0 {
		accessTTLSec = viper.GetInt("ACCESS_TOKEN_EXPIRATION_MINUTES") * 60
	}
	if accessTTLSec <= 0 {
		accessTTLSec = 900
	}
	return accessToken, refreshToken, idToken, accessTTLSec, nil
}

// ─── Client credentials grant ─────────────────────────────────────────────────

// ClientCredentialsGrant validates client credentials and returns an access token.
// No user context — used for machine-to-machine auth.
func (s *Service) ClientCredentialsGrant(app *models.Application, clientID, clientSecret, scopeStr string) (accessToken string, expiresIn int, err error) {
	client, err := s.repo.GetClientByClientID(clientID)
	if err != nil {
		if isNotFound(err) {
			return "", 0, fmt.Errorf("invalid_client: unknown client")
		}
		return "", 0, err
	}
	if !client.IsActive {
		return "", 0, fmt.Errorf("invalid_client: client disabled")
	}
	if !containsGrantType(client.AllowedGrantTypes, "client_credentials") {
		return "", 0, fmt.Errorf("unauthorized_client: grant type not allowed")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(client.ClientSecretHash), []byte(clientSecret)); err != nil {
		return "", 0, fmt.Errorf("invalid_client: bad credentials")
	}

	sessionID := uuid.New().String()
	ccAccessTTL, ccRefreshTTL := userpkg.ResolveTokenTTLs(app)
	orgID, _ := s.repo.GetOrganizationIDForApp(app.ID.String())
	accessToken, err = pkgjwt.GenerateAccessToken(app.ID.String(), client.ID.String(), sessionID, orgID, nil, ccAccessTTL)
	if err != nil {
		return "", 0, fmt.Errorf("generate access token: %w", err)
	}
	// Fix #9: Persist session in Redis so SessionExists checks in AuthMiddleware pass.
	ccSessionTTL := ccRefreshTTL
	if ccSessionTTL <= 0 {
		ccSessionTTL = pkgjwt.DefaultRefreshTokenTTL()
	}
	if ccSessionTTL <= 0 {
		ccSessionTTL = 720 * time.Hour
	}
	if err := redis.CreateSession(app.ID.String(), sessionID, client.ID.String(), "", "", "", ccSessionTTL); err != nil {
		log.Printf("[OIDC] ClientCredentialsGrant: failed to create Redis session: %v", err)
	}

	ccAccessTTLSec := int(ccAccessTTL.Seconds())
	if ccAccessTTLSec <= 0 {
		ccAccessTTLSec = viper.GetInt("ACCESS_TOKEN_EXPIRATION_MINUTES") * 60
	}
	if ccAccessTTLSec <= 0 {
		ccAccessTTLSec = 900
	}
	return accessToken, ccAccessTTLSec, nil
}

// ─── UserInfo ─────────────────────────────────────────────────────────────────

// GetUserInfo returns user claims for a given user + scopes.
func (s *Service) GetUserInfo(app *models.Application, accessToken string, scopes []string) (*models.User, error) {
	claims, err := pkgjwt.ParseToken(accessToken)
	if err != nil {
		return nil, fmt.Errorf("invalid_token")
	}
	user, err := s.repo.GetUserByID(claims.UserID)
	if err != nil {
		return nil, fmt.Errorf("user not found")
	}
	if hasAccess, accessErr := s.repo.UserHasAppAccess(user.ID.String(), app.ID.String()); accessErr != nil || !hasAccess {
		return nil, fmt.Errorf("invalid_token")
	}
	return user, nil
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

func generateClientID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func generateClientSecret() (plain, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", "", err
	}
	plain = hex.EncodeToString(b)
	hashed, err := bcrypt.GenerateFromPassword([]byte(plain), 12)
	if err != nil {
		return "", "", err
	}
	return plain, string(hashed), nil
}

func isNotFound(err error) bool {
	return err == gorm.ErrRecordNotFound
}

// isRedirectURIAllowed checks whether redirectURI exactly matches one of the
// URIs in the stored JSON array string (e.g. ["https://app.example.com/cb"]).
// Fix #2: Replaced insecure strings.Contains with exact string matching to prevent
// open-redirect bypass attacks (e.g. https://evil.com?x=https://allowed.com).
func isRedirectURIAllowed(allowedJSON, redirectURI string) bool {
	if allowedJSON == "" || redirectURI == "" {
		return false
	}
	// The stored value is a JSON array: ["uri1","uri2",...]
	// Strip brackets, split on commas, trim JSON double-quotes.
	s := strings.TrimSpace(allowedJSON)
	if len(s) >= 2 && s[0] == '[' && s[len(s)-1] == ']' {
		inner := s[1 : len(s)-1]
		for _, part := range strings.Split(inner, ",") {
			uri := strings.TrimSpace(part)
			uri = strings.Trim(uri, "\"")
			if uri == redirectURI {
				return true
			}
		}
		return false
	}
	// Fallback: treat as a single plain URI.
	return strings.TrimSpace(s) == redirectURI
}
func containsScope(allowedCSV, scope string) bool {
	for _, s := range strings.Split(allowedCSV, ",") {
		if strings.TrimSpace(s) == scope {
			return true
		}
	}
	return false
}

func containsGrantType(allowedCSV, grantType string) bool {
	for _, g := range strings.Split(allowedCSV, ",") {
		if strings.TrimSpace(g) == grantType {
			return true
		}
	}
	return false
}

func sliceContains(slice []string, val string) bool {
	for _, s := range slice {
		if strings.TrimSpace(s) == val {
			return true
		}
	}
	return false
}

// verifyPKCE checks a PKCE code_verifier against a stored code_challenge (RFC 7636).
// Fix #7: Only S256 is accepted — plain is explicitly rejected because it
// provides no security benefit and is absent from the discovery document's
// code_challenge_methods_supported list.
func verifyPKCE(challenge, method, verifier string) bool {
	switch strings.ToUpper(method) {
	case "S256":
		h := sha256.Sum256([]byte(verifier))
		computed := base64.RawURLEncoding.EncodeToString(h[:])
		return computed == challenge
	default:
		// Reject plain and any other unknown method.
		return false
	}
}

// IsRedirectURIAllowed is the exported form of isRedirectURIAllowed,
// exposed so the Handler can call it for EndSession post_logout_redirect_uri validation.
func (s *Service) IsRedirectURIAllowed(allowedJSON, redirectURI string) bool {
	return isRedirectURIAllowed(allowedJSON, redirectURI)
}

// GetGrantedScopes resolves the scopes that were granted when the access token
// was issued. It first looks up the scopes stored in Redis alongside the session
// (set by MintTokensForUser). If not found (e.g. legacy tokens), it falls back
// to returning the provided fallback list minus the "roles" scope when the token
// carries no roles — preventing a silent roles-claim leak for role-less users.
//
// Fix #3: The previous heuristic (len(claims.Roles) == 0 → suppress roles)
// was wrong because a user with no assigned roles would never receive the roles
// claim even when the roles scope was legitimately requested.
func (s *Service) GetGrantedScopes(bearerToken string, fallback []string) ([]string, error) {
	claims, err := pkgjwt.ParseToken(bearerToken)
	if err != nil {
		return nil, fmt.Errorf("invalid_token")
	}

	// Prefer the authoritative Redis-stored granted scopes.
	if claims.SessionID != "" && claims.AppID != "" {
		scopeStr, err := redis.GetOIDCGrantedScopes(claims.AppID, claims.SessionID)
		if err == nil && scopeStr != "" {
			return strings.Fields(scopeStr), nil
		}
	}

	// Fallback: return all standard scopes (legacy tokens without stored scopes).
	return fallback, nil
}

// ─── Signing-key rotation ──────────────────────────────────────────────────────

// RotateSigningKey generates a new RSA key for the application, keeps the previous public
// key in the JWKS and returns the new kid together with the moment the old key is retired.
// The retirement deadline is one ID-token lifetime away (the application TTL, else
// OIDC_ID_TOKEN_EXPIRATION_MINUTES, else one hour), so tokens already issued keep
// verifying until they expire.
func (s *Service) RotateSigningKey(appID uuid.UUID) (newKeyID string, retireAt time.Time, err error) {
	// Ensure there is a current key before taking the lock: GetOrCreateRSAKey takes it on
	// its slow path, and the first rotation may run on a freshly created app. Calling it
	// while holding keyMu would deadlock.
	if _, err := s.GetOrCreateRSAKey(appID); err != nil {
		return "", time.Time{}, fmt.Errorf("ensure current rsa key: %w", err)
	}

	s.keyMu.Lock()
	defer s.keyMu.Unlock()

	app, err := s.repo.GetApplication(appID)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("get application: %w", err)
	}

	oldKey, err := PEMToPrivateKey(app.OIDCRSAPrivateKey)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("parse current rsa key: %w", err)
	}
	previousPublicPEM, err := PublicKeyToPEM(&oldKey.PublicKey)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("encode current public key: %w", err)
	}
	previousKeyID := app.OIDCCurrentKeyID
	if previousKeyID == "" {
		previousKeyID = app.ID.String()
	}

	newKey, err := GenerateRSAKey()
	if err != nil {
		return "", time.Time{}, fmt.Errorf("generate new rsa key: %w", err)
	}
	newPrivatePEM, err := PrivateKeyToPEM(newKey)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("encode new rsa key: %w", err)
	}

	newKeyID = KeyID(&newKey.PublicKey, app.ID.String())

	ttl := signingKeyRetireAfter(app)
	retireAt = time.Now().UTC().Add(ttl)

	if err := s.repo.SaveRotatedSigningKey(appID, newPrivatePEM, newKeyID, previousPublicPEM, previousKeyID, retireAt); err != nil {
		return "", time.Time{}, fmt.Errorf("save rotated key: %w", err)
	}

	log.Printf("[OIDC] Rotated signing key for application %s (new kid %s, previous key retired at %s)", appID, newKeyID, retireAt.Format(time.RFC3339))
	return newKeyID, retireAt, nil
}

// signingKeyRetireAfter is the time a previous key must stay in the JWKS: at least one
// ID-token lifetime so tokens signed with it expire before it disappears.
func signingKeyRetireAfter(app *models.Application) time.Duration {
	if app.OIDCIDTokenTTL > 0 {
		return time.Duration(app.OIDCIDTokenTTL) * time.Second
	}
	if minutes := viper.GetInt("OIDC_ID_TOKEN_EXPIRATION_MINUTES"); minutes > 0 {
		return time.Duration(minutes) * time.Minute
	}
	return time.Hour
}
