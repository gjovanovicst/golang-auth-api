package oidc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
)

const (
	// ClientBundleFormat identifies an OIDC client export document.
	ClientBundleFormat = "auth-api.oidc-clients"
	// ClientBundleVersion is the schema version of the bundle.
	ClientBundleVersion = 1
)

var (
	allowedImportGrants = map[string]bool{
		"authorization_code": true,
		"client_credentials": true,
		"refresh_token":      true,
	}
	allowedImportScopes = map[string]bool{
		"openid":  true,
		"profile": true,
		"email":   true,
		"roles":   true,
	}
	allowedImportThemes = map[string]bool{"auto": true, "light": true, "dark": true}
)

// ClientBundle is the portable representation of one application's OIDC clients.
// Secrets are never part of it: ClientSecretHash is not serialisable and no plaintext
// secret is stored anywhere after creation.
type ClientBundle struct {
	Format        string         `json:"format"`
	Version       int            `json:"version"`
	ApplicationID string         `json:"application_id"`
	ExportedAt    time.Time      `json:"exported_at"`
	Clients       []ClientExport `json:"clients"`
}

// ClientExport is a single client's metadata inside a bundle.
type ClientExport struct {
	ClientID          string   `json:"client_id"`
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	RedirectURIs      []string `json:"redirect_uris"`
	AllowedGrantTypes []string `json:"allowed_grant_types"`
	AllowedScopes     []string `json:"allowed_scopes"`
	RequireConsent    bool     `json:"require_consent"`
	IsConfidential    bool     `json:"is_confidential"`
	PKCERequired      bool     `json:"pkce_required"`
	LogoURL           string   `json:"logo_url,omitempty"`
	LoginTheme        string   `json:"login_theme"`
	LoginPrimaryColor string   `json:"login_primary_color,omitempty"`
	IsActive          bool     `json:"is_active"`
}

// ImportedClient is one client created by an import. ClientSecret is present only for a
// confidential client and only in the response that created it.
type ImportedClient struct {
	ClientID     string `json:"client_id"`
	Name         string `json:"name"`
	ClientSecret string `json:"client_secret,omitempty"`
}

// ImportConflict describes a client the importer refused to overwrite.
type ImportConflict struct {
	ClientID string `json:"client_id,omitempty"`
	Name     string `json:"name"`
	Reason   string `json:"reason"`
}

// ImportResult is the summary of an import (or a dry run).
type ImportResult struct {
	DryRun    bool             `json:"dry_run"`
	Created   []ImportedClient `json:"created"`
	Conflicts []ImportConflict `json:"conflicts"`
}

// clientToExport converts a stored client into bundle form.
func clientToExport(client *models.OIDCClient) (ClientExport, error) {
	uris := []string{}
	if strings.TrimSpace(client.RedirectURIs) != "" {
		if err := json.Unmarshal([]byte(client.RedirectURIs), &uris); err != nil {
			return ClientExport{}, fmt.Errorf("client %s: invalid redirect_uris JSON: %w", client.ClientID, err)
		}
	}

	return ClientExport{
		ClientID:          client.ClientID,
		Name:              client.Name,
		Description:       client.Description,
		RedirectURIs:      uris,
		AllowedGrantTypes: splitCSV(client.AllowedGrantTypes),
		AllowedScopes:     splitCSV(client.AllowedScopes),
		RequireConsent:    client.RequireConsent,
		IsConfidential:    client.IsConfidential,
		PKCERequired:      client.PKCERequired,
		LogoURL:           client.LogoURL,
		LoginTheme:        client.LoginTheme,
		LoginPrimaryColor: client.LoginPrimaryColor,
		IsActive:          client.IsActive,
	}, nil
}

// clientFromExport converts bundle metadata into a model ready to insert. The secret hash
// is supplied by the caller (the importer always issues a fresh secret).
func clientFromExport(appID uuid.UUID, in ClientExport, clientID, secretHash string) *models.OIDCClient {
	theme := in.LoginTheme
	if theme == "" {
		theme = "auto"
	}
	uris, err := json.Marshal(in.RedirectURIs)
	if err != nil {
		uris = []byte("[]")
	}

	return &models.OIDCClient{
		AppID:             appID,
		Name:              in.Name,
		Description:       in.Description,
		ClientID:          clientID,
		ClientSecretHash:  secretHash,
		RedirectURIs:      string(uris),
		AllowedGrantTypes: strings.Join(in.AllowedGrantTypes, ","),
		AllowedScopes:     strings.Join(in.AllowedScopes, " "),
		RequireConsent:    in.RequireConsent,
		IsConfidential:    in.IsConfidential,
		PKCERequired:      in.PKCERequired,
		LogoURL:           in.LogoURL,
		LoginTheme:        theme,
		LoginPrimaryColor: in.LoginPrimaryColor,
		IsActive:          in.IsActive,
	}
}

func splitCSV(value string) []string {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// ValidateClientBundle checks a bundle before anything is written. A malformed bundle is
// rejected as a whole; conflicts with existing clients are reported per client instead.
func ValidateClientBundle(bundle *ClientBundle) error {
	if bundle == nil {
		return errors.New("bundle is required")
	}
	if bundle.Format != ClientBundleFormat {
		return fmt.Errorf("unsupported bundle format %q", bundle.Format)
	}
	if bundle.Version != ClientBundleVersion {
		return fmt.Errorf("unsupported bundle version %d (expected %d)", bundle.Version, ClientBundleVersion)
	}
	if len(bundle.Clients) == 0 {
		return errors.New("bundle contains no clients")
	}

	for i, client := range bundle.Clients {
		label := fmt.Sprintf("client[%d]", i)
		if strings.TrimSpace(client.Name) == "" {
			return fmt.Errorf("%s: name is required", label)
		}
		if len(client.ClientID) > 255 || strings.ContainsAny(client.ClientID, " \t\r\n") {
			return fmt.Errorf("%s: invalid client_id", label)
		}
		if len(client.RedirectURIs) == 0 {
			return fmt.Errorf("%s: at least one redirect URI is required", label)
		}
		for _, uri := range client.RedirectURIs {
			parsed, err := url.ParseRequestURI(uri)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
				return fmt.Errorf("%s: invalid redirect URI %q", label, uri)
			}
		}
		if len(client.AllowedGrantTypes) == 0 {
			return fmt.Errorf("%s: at least one grant type is required", label)
		}
		for _, grant := range client.AllowedGrantTypes {
			if !allowedImportGrants[grant] {
				return fmt.Errorf("%s: unsupported grant type %q", label, grant)
			}
		}
		if len(client.AllowedScopes) == 0 {
			return fmt.Errorf("%s: at least one scope is required", label)
		}
		for _, scope := range client.AllowedScopes {
			if !allowedImportScopes[scope] {
				return fmt.Errorf("%s: unsupported scope %q", label, scope)
			}
		}
		if client.LoginTheme != "" && !allowedImportThemes[client.LoginTheme] {
			return fmt.Errorf("%s: unsupported login_theme %q", label, client.LoginTheme)
		}
	}

	return nil
}

// planImport decides what to create and what to report as a conflict. A client whose
// client_id is already in use (or appears twice in the bundle) is never overwritten.
func planImport(clients []ClientExport, existingIDs map[string]bool) ([]ClientExport, []ImportConflict) {
	creates := make([]ClientExport, 0, len(clients))
	conflicts := make([]ImportConflict, 0)
	seen := make(map[string]bool, len(clients))

	for _, client := range clients {
		if client.ClientID != "" {
			switch {
			case existingIDs[client.ClientID]:
				conflicts = append(conflicts, ImportConflict{
					ClientID: client.ClientID,
					Name:     client.Name,
					Reason:   "client_id already exists",
				})
				continue
			case seen[client.ClientID]:
				conflicts = append(conflicts, ImportConflict{
					ClientID: client.ClientID,
					Name:     client.Name,
					Reason:   "duplicate client_id in bundle",
				})
				continue
			}
			seen[client.ClientID] = true
		}
		creates = append(creates, client)
	}

	return creates, conflicts
}

// ExportClients returns the metadata bundle for an application. No secret material is
// included: hashes are not serialisable and plaintext secrets exist only at creation.
func (s *Service) ExportClients(appID uuid.UUID) (*ClientBundle, error) {
	clients, err := s.repo.ListClientsByApp(appID)
	if err != nil {
		return nil, fmt.Errorf("list clients: %w", err)
	}

	bundle := &ClientBundle{
		Format:        ClientBundleFormat,
		Version:       ClientBundleVersion,
		ApplicationID: appID.String(),
		ExportedAt:    time.Now().UTC(),
		Clients:       make([]ClientExport, 0, len(clients)),
	}
	for i := range clients {
		exported, err := clientToExport(&clients[i])
		if err != nil {
			return nil, err
		}
		bundle.Clients = append(bundle.Clients, exported)
	}

	return bundle, nil
}

// ImportClients creates the clients of a bundle for an application. It validates the
// whole bundle first, reports conflicts instead of overwriting, and issues a fresh secret
// for every confidential client (returned once). With dryRun it writes nothing.
func (s *Service) ImportClients(appID uuid.UUID, bundle *ClientBundle, dryRun bool) (*ImportResult, error) {
	if err := ValidateClientBundle(bundle); err != nil {
		return nil, err
	}

	existingIDs, err := s.repo.AllClientIDs()
	if err != nil {
		return nil, fmt.Errorf("list existing clients: %w", err)
	}

	creates, conflicts := planImport(bundle.Clients, existingIDs)
	result := &ImportResult{
		DryRun:    dryRun,
		Created:   make([]ImportedClient, 0, len(creates)),
		Conflicts: conflicts,
	}

	for _, incoming := range creates {
		clientID := incoming.ClientID
		if clientID == "" {
			clientID = generateClientID()
		}

		plainSecret, hash, err := generateClientSecret()
		if err != nil {
			return nil, fmt.Errorf("generate client secret: %w", err)
		}

		model := clientFromExport(appID, incoming, clientID, hash)
		if !dryRun {
			if err := s.repo.CreateClient(model); err != nil {
				return nil, fmt.Errorf("create client %s: %w", clientID, err)
			}
		}

		item := ImportedClient{ClientID: clientID, Name: incoming.Name}
		if incoming.IsConfidential {
			item.ClientSecret = plainSecret
		}
		result.Created = append(result.Created, item)
	}

	return result, nil
}
