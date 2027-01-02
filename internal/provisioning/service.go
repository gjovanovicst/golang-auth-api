// Package provisioning manages outbound SCIM 2.0 targets: external servers that receive the
// users and selected teams of one organisation.
package provisioning

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gjovanovicst/auth_api/internal/outbound"
	"github.com/gjovanovicst/auth_api/internal/webhook"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// MaxTargetsPerOrganization limits the targets of one organisation.
	MaxTargetsPerOrganization = 20
	// AllowPrivateHostsEnv names the allowlist of trusted internal SCIM servers.
	AllowPrivateHostsEnv = "SCIM_ALLOW_PRIVATE_HOSTS"

	maxTargetTeams      = 200
	maxNameLength       = 100
	maxBaseURLLength    = 2048
	maxCredentialLength = 4096
	requestTimeout      = 10 * time.Second
)

// Errors with messages that are safe to show to an administrator.
var (
	ErrTargetNotFound     = errors.New("SCIM target not found")
	ErrTargetNameTaken    = errors.New("a SCIM target with this name already exists in this organization")
	ErrTargetLimit        = fmt.Errorf("an organization can have at most %d SCIM targets", MaxTargetsPerOrganization)
	ErrEncryptionDisabled = errors.New("SCIM credential encryption is not configured: set WEBHOOK_SECRET_ENCRYPTION_KEY")
)

// InputError is a validation error whose message may be shown to an administrator.
type InputError struct{ Message string }

func (e *InputError) Error() string { return e.Message }

func invalidf(format string, args ...interface{}) error {
	return &InputError{Message: fmt.Sprintf(format, args...)}
}

// TargetInput is a create or update request. On update, nil keeps the stored value.
type TargetInput struct {
	Name            *string
	BaseURL         *string
	Credential      *string // Empty also keeps the stored credential
	Scope           *string
	ApplicationID   *string
	TeamIDs         *[]string
	DeleteOnRemoval *bool
	Enabled         *bool
}

// Service stores SCIM targets and tests the connection to them.
type Service struct {
	DB     *gorm.DB
	Cipher *webhook.Cipher
	// PublicURL is this deployment's own address. Targets on it are refused, because they
	// would send users back to the organisation they came from.
	PublicURL string

	policy outbound.Policy
}

// NewService constructs the service.
func NewService(db *gorm.DB, cipher *webhook.Cipher, publicURL string) *Service {
	return &Service{
		DB: db, Cipher: cipher, PublicURL: publicURL,
		policy: outbound.Policy{Name: "SCIM target", AllowHostsEnv: AllowPrivateHostsEnv, RequireHTTPS: true},
	}
}

// ListTargets returns the targets of an organisation, by name.
func (s *Service) ListTargets(organizationID uuid.UUID) ([]models.SCIMTarget, error) {
	var targets []models.SCIMTarget
	err := s.DB.Preload("Teams").Where("organization_id = ?", organizationID).
		Order("lower(name)").Find(&targets).Error
	return targets, err
}

// GetTarget returns one target. A target of another organisation is ErrTargetNotFound.
func (s *Service) GetTarget(organizationID, targetID uuid.UUID) (*models.SCIMTarget, error) {
	return findTarget(s.DB.Preload("Teams"), organizationID, targetID)
}

func findTarget(db *gorm.DB, organizationID, targetID uuid.UUID) (*models.SCIMTarget, error) {
	var target models.SCIMTarget
	err := db.Where("id = ? AND organization_id = ?", targetID, organizationID).First(&target).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTargetNotFound
	}
	if err != nil {
		return nil, err
	}
	return &target, nil
}

// CreateTarget stores a new target. It is disabled unless the input enables it.
func (s *Service) CreateTarget(organizationID uuid.UUID, input TargetInput, actor string) (*models.SCIMTarget, error) {
	target := &models.SCIMTarget{
		ID: uuid.New(), OrganizationID: organizationID,
		Scope: models.SCIMTargetScopeApplication, CreatedBy: truncate(actor, 255),
	}
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		// The organisation row serialises creates, so the limit cannot be passed in parallel.
		var organization models.Organization
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("id = ?", organizationID).First(&organization).Error; err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&models.SCIMTarget{}).Where("organization_id = ?", organizationID).Count(&count).Error; err != nil {
			return err
		}
		if count >= MaxTargetsPerOrganization {
			return ErrTargetLimit
		}
		teams, err := s.apply(tx, target, input)
		if err != nil {
			return err
		}
		if err := tx.Omit(clause.Associations).Create(target).Error; err != nil {
			return err
		}
		return replaceTeams(tx, target, teams)
	})
	if err != nil {
		return nil, storageError(err)
	}
	return target, nil
}

// UpdateTarget changes a target. A new base URL needs the credential again: otherwise an
// administrator who cannot read the credential could have it sent to their own server.
func (s *Service) UpdateTarget(organizationID, targetID uuid.UUID, input TargetInput) (*models.SCIMTarget, error) {
	var target *models.SCIMTarget
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		// The lock keeps the base URL and the credential a consistent pair.
		target, err = findTarget(tx.Clauses(clause.Locking{Strength: "UPDATE"}), organizationID, targetID)
		if err != nil {
			return err
		}
		teams, err := s.apply(tx, target, input)
		if err != nil {
			return err
		}
		if err := tx.Omit(clause.Associations).Save(target).Error; err != nil {
			return err
		}
		return replaceTeams(tx, target, teams)
	})
	if err != nil {
		return nil, storageError(err)
	}
	return target, nil
}

// DeleteTarget removes a target and its credential. Accounts at the server are not changed.
func (s *Service) DeleteTarget(organizationID, targetID uuid.UUID) error {
	result := s.DB.Where("id = ? AND organization_id = ?", targetID, organizationID).Delete(&models.SCIMTarget{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrTargetNotFound
	}
	return nil
}

// Option is an application or a team that an administrator can choose for a target.
type Option struct {
	ID   uuid.UUID
	Name string
}

// Options lists the applications and teams of an organisation.
func (s *Service) Options(organizationID uuid.UUID) (applications, teams []Option, err error) {
	err = s.DB.Model(&models.Application{}).Select("applications.id, applications.name").
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("tenants.organization_id = ?", organizationID).Order("applications.name").Scan(&applications).Error
	if err != nil {
		return nil, nil, err
	}
	err = s.DB.Model(&models.Team{}).Select("id, name").
		Where("organization_id = ?", organizationID).Order("name").Scan(&teams).Error
	return applications, teams, err
}

// apply validates input and writes it to target. It returns the selected teams.
func (s *Service) apply(tx *gorm.DB, target *models.SCIMTarget, input TargetInput) ([]uuid.UUID, error) {
	if input.Name != nil {
		target.Name = strings.TrimSpace(*input.Name)
	}
	if target.Name == "" || utf8.RuneCountInString(target.Name) > maxNameLength ||
		strings.ContainsFunc(target.Name, unicode.IsControl) {
		return nil, invalidf("name is required and can have at most %d characters", maxNameLength)
	}

	credential := ""
	if input.Credential != nil {
		credential = strings.TrimSpace(*input.Credential)
	}
	if input.BaseURL != nil || target.BaseURL == "" {
		raw := ""
		if input.BaseURL != nil {
			raw = *input.BaseURL
		}
		baseURL, err := s.normalizeBaseURL(raw)
		if err != nil {
			return nil, err
		}
		if target.BaseURL != "" && baseURL != target.BaseURL && credential == "" {
			return nil, invalidf("enter the credential again when you change the base URL")
		}
		target.BaseURL = baseURL
	}
	if credential != "" {
		if err := s.setCredential(target, credential); err != nil {
			return nil, err
		}
	}
	if len(target.CredentialEnc) == 0 {
		return nil, invalidf("credential is required")
	}

	if err := applyScope(tx, target, input); err != nil {
		return nil, err
	}
	if input.DeleteOnRemoval != nil {
		target.DeleteOnRemoval = *input.DeleteOnRemoval
	}
	if input.Enabled != nil {
		target.Enabled = *input.Enabled
	}
	if input.TeamIDs == nil {
		return currentTeams(tx, target.ID)
	}
	return validateTeams(tx, target.OrganizationID, *input.TeamIDs)
}

func (s *Service) normalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", invalidf("base URL is required")
	}
	if len(raw) > maxBaseURLLength {
		return "", invalidf("base URL can have at most %d characters", maxBaseURLLength)
	}
	if err := s.checkURL(raw); err != nil {
		return "", err
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", invalidf("invalid SCIM target URL")
	}
	if parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(raw, "#") {
		return "", invalidf("base URL must not contain a query or a fragment")
	}
	return raw, nil
}

// checkURL applies the address policy and refuses this deployment's own address. It runs when
// a target is saved and again before every request, because the configuration can change.
func (s *Service) checkURL(raw string) error {
	if err := s.policy.ValidateURL(raw); err != nil {
		return &InputError{Message: err.Error()}
	}
	if s.isOwnAddress(raw) {
		return invalidf("SCIM target must not be this Auth API deployment")
	}
	return nil
}

func (s *Service) isOwnAddress(raw string) bool {
	target, err := url.Parse(raw)
	if err != nil {
		return false
	}
	own, err := url.Parse(strings.TrimSpace(s.PublicURL))
	if err != nil || own.Hostname() == "" {
		return false
	}
	if outbound.NormalizeHost(target.Hostname()) != outbound.NormalizeHost(own.Hostname()) {
		return false
	}
	targetPort, ownPort := outbound.Port(target), outbound.Port(own)
	// Ports 80 and 443 of one host are the same site: http normally redirects to https.
	standard := func(port string) bool { return port == "80" || port == "443" }
	return targetPort == ownPort || (standard(targetPort) && standard(ownPort))
}

func (s *Service) setCredential(target *models.SCIMTarget, credential string) error {
	if len(credential) > maxCredentialLength {
		return invalidf("credential can have at most %d characters", maxCredentialLength)
	}
	for _, r := range credential {
		if r <= ' ' || r > '~' {
			return invalidf("credential must be a bearer token without spaces; leave out the word Bearer")
		}
	}
	if !s.Cipher.Enabled() {
		return ErrEncryptionDisabled
	}
	encrypted, version, err := s.Cipher.Encrypt(credential)
	if err != nil {
		return err
	}
	target.CredentialEnc, target.CredentialKeyVersion = encrypted, version
	return nil
}

func applyScope(tx *gorm.DB, target *models.SCIMTarget, input TargetInput) error {
	if input.Scope != nil && strings.TrimSpace(*input.Scope) != "" {
		target.Scope = strings.TrimSpace(*input.Scope)
	}
	switch target.Scope {
	case models.SCIMTargetScopeOrganization:
		if input.ApplicationID != nil && strings.TrimSpace(*input.ApplicationID) != "" {
			return invalidf("application is not used with the organization scope")
		}
		target.ApplicationID = nil
		return nil
	case models.SCIMTargetScopeApplication:
	default:
		return invalidf("scope must be application or organization")
	}
	if input.ApplicationID != nil {
		id, err := uuid.Parse(strings.TrimSpace(*input.ApplicationID))
		if err != nil {
			return invalidf("application is required for the application scope")
		}
		target.ApplicationID = &id
	}
	if target.ApplicationID == nil {
		return invalidf("application is required for the application scope")
	}
	var count int64
	err := tx.Model(&models.Application{}).
		Joins("JOIN tenants ON tenants.id = applications.tenant_id").
		Where("applications.id = ? AND tenants.organization_id = ?", *target.ApplicationID, target.OrganizationID).
		Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return invalidf("application not found in this organization")
	}
	return nil
}

func currentTeams(tx *gorm.DB, targetID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := tx.Model(&models.SCIMTargetTeam{}).Where("target_id = ?", targetID).Pluck("team_id", &ids).Error
	return ids, err
}

func validateTeams(tx *gorm.DB, organizationID uuid.UUID, raw []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(raw))
	seen := make(map[uuid.UUID]bool, len(raw))
	for _, value := range raw {
		id, err := uuid.Parse(strings.TrimSpace(value))
		if err != nil {
			return nil, invalidf("invalid team ID")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) > maxTargetTeams {
		return nil, invalidf("a target can have at most %d teams", maxTargetTeams)
	}
	if len(ids) == 0 {
		return ids, nil
	}
	var count int64
	err := tx.Model(&models.Team{}).Where("organization_id = ? AND id IN ?", organizationID, ids).Count(&count).Error
	if err != nil {
		return nil, err
	}
	if count != int64(len(ids)) {
		return nil, invalidf("team not found in this organization")
	}
	return ids, nil
}

// replaceTeams stores the selection and keeps unchanged rows.
func replaceTeams(tx *gorm.DB, target *models.SCIMTarget, ids []uuid.UUID) error {
	remove := tx.Where("target_id = ?", target.ID)
	if len(ids) > 0 {
		remove = remove.Where("team_id NOT IN ?", ids)
	}
	if err := remove.Delete(&models.SCIMTargetTeam{}).Error; err != nil {
		return err
	}
	target.Teams = make([]models.SCIMTargetTeam, 0, len(ids))
	for _, id := range ids {
		target.Teams = append(target.Teams, models.SCIMTargetTeam{TargetID: target.ID, TeamID: id})
	}
	if len(ids) == 0 {
		return nil
	}
	rows := append([]models.SCIMTargetTeam(nil), target.Teams...)
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

func storageError(err error) error {
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "idx_scim_targets_org_name") {
		return ErrTargetNameTaken
	}
	return err
}

func truncate(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit])
	}
	return value
}
