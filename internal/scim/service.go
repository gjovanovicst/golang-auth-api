package scim

import (
	stderrors "errors"
	"net/mail"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/internal/log"
	"github.com/gjovanovicst/auth_api/internal/rbac"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Service implements SCIM token management and organisation provisioning.
type Service struct {
	Repo *Repository
	RBAC *rbac.Service
}

// NewService constructs a SCIM service.
func NewService(repo *Repository, rbacService *rbac.Service) *Service {
	return &Service{Repo: repo, RBAC: rbacService}
}

// ─── Token lifecycle ────────────────────────────────────────────────────────────

func (s *Service) ListTokens(organizationID string) ([]models.SCIMToken, error) {
	return s.Repo.ListTokens(organizationID)
}

// CreateToken creates a new SCIM bearer token for the organisation. The plaintext is
// returned exactly once.
func (s *Service) CreateToken(organizationID, label, actor string) (*models.SCIMToken, string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		return nil, "", statusError(400, "invalidValue", "Token label is required")
	}
	if len(label) > 255 {
		return nil, "", statusError(400, "invalidValue", "Token label is too long")
	}
	orgID, err := uuid.Parse(organizationID)
	if err != nil {
		return nil, "", statusError(400, "invalidValue", "Invalid organisation")
	}
	plaintext, hash, prefix, err := GenerateToken()
	if err != nil {
		return nil, "", statusError(500, "", "Failed to generate token")
	}
	token := &models.SCIMToken{
		OrganizationID: orgID,
		Label:          label,
		TokenHash:      hash,
		TokenPrefix:    prefix,
		CreatedBy:      actor,
	}
	if err := s.Repo.CreateToken(token); err != nil {
		return nil, "", statusError(500, "", "Failed to save token")
	}
	s.audit(organizationID, actor, "scim_token_created", uuid.Nil, map[string]interface{}{
		"token_id": token.ID.String(), "token_prefix": token.TokenPrefix, "label": token.Label,
	})
	return token, plaintext, nil
}

// RotateToken replaces an active token's secret; the old secret stops working immediately.
func (s *Service) RotateToken(organizationID, tokenID, actor string) (*models.SCIMToken, string, error) {
	token, err := s.Repo.GetTokenByID(tokenID, organizationID)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", statusError(404, "", "SCIM token not found")
		}
		return nil, "", statusError(500, "", "Failed to load token")
	}
	if token.RevokedAt != nil {
		return nil, "", statusError(409, "mutability", "A revoked SCIM token cannot be rotated; create a new token")
	}
	plaintext, hash, prefix, genErr := GenerateToken()
	if genErr != nil {
		return nil, "", statusError(500, "", "Failed to generate token")
	}
	if err := s.Repo.UpdateTokenHash(tokenID, hash, prefix); err != nil {
		return nil, "", statusError(500, "", "Failed to rotate token")
	}
	s.audit(organizationID, actor, "scim_token_rotated", uuid.Nil, map[string]interface{}{
		"token_id": token.ID.String(), "token_prefix": prefix, "label": token.Label,
	})
	updated, err := s.Repo.GetTokenByID(tokenID, organizationID)
	if err != nil {
		return token, plaintext, nil
	}
	return updated, plaintext, nil
}

// RevokeToken revokes an active token. Revoking an already-revoked token is a no-op.
func (s *Service) RevokeToken(organizationID, tokenID, actor string) error {
	token, err := s.Repo.GetTokenByID(tokenID, organizationID)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return statusError(404, "", "SCIM token not found")
		}
		return statusError(500, "", "Failed to load token")
	}
	if token.RevokedAt != nil {
		return nil
	}
	if _, err := s.Repo.RevokeToken(tokenID, organizationID); err != nil {
		return statusError(500, "", "Failed to revoke token")
	}
	s.audit(organizationID, actor, "scim_token_revoked", uuid.Nil, map[string]interface{}{
		"token_id": token.ID.String(), "token_prefix": token.TokenPrefix, "label": token.Label,
	})
	return nil
}

// AuthenticateToken resolves an active SCIM bearer token and updates last_used_at.
func (s *Service) AuthenticateToken(plaintext string) (*models.SCIMToken, error) {
	if strings.TrimSpace(plaintext) == "" {
		return nil, statusError(401, "invalidCredentials", "SCIM bearer token required")
	}
	token, err := s.Repo.GetActiveTokenByHash(HashToken(plaintext))
	if err != nil {
		return nil, statusError(401, "invalidCredentials", "Invalid or revoked SCIM token")
	}
	_ = s.Repo.TouchTokenLastUsed(token.ID.String())
	return token, nil
}

// ─── Users ──────────────────────────────────────────────────────────────────────

func (s *Service) ListUsers(organizationID string, q UserQuery, startIndex, count int, sortBy, sortOrder string) ([]models.User, int, error) {
	return s.Repo.ListUsers(organizationID, q, startIndex, count, sortBy, sortOrder)
}

func (s *Service) GetUser(organizationID, id string) (*models.User, error) {
	user, err := s.Repo.GetUserByID(organizationID, id)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, statusError(404, "", "User not found")
		}
		return nil, statusError(500, "", "Failed to load user")
	}
	return user, nil
}

// CreateUser creates an organisation identity without inventing app access.
func (s *Service) CreateUser(organizationID string, in UserInput, actor string) (*models.User, error) {
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return nil, statusError(400, "invalidValue", "A valid userName/email is required")
	}
	orgID, parseErr := uuid.Parse(organizationID)
	if parseErr != nil {
		return nil, statusError(400, "invalidValue", "Invalid organisation")
	}
	if _, findErr := s.Repo.GetUserByEmail(organizationID, email); findErr == nil {
		return nil, statusError(409, "uniqueness", "A user with this userName already exists in the organisation")
	} else if !stderrors.Is(findErr, gorm.ErrRecordNotFound) {
		return nil, statusError(500, "", "Failed to check existing user")
	}
	user := &models.User{
		ID:             uuid.New(),
		OrganizationID: orgID,
		Email:          email,
		Name:           displayName(in.DisplayName, in.FirstName, in.LastName),
		FirstName:      strings.TrimSpace(in.FirstName),
		LastName:       strings.TrimSpace(in.LastName),
		SCIMExternalID: strings.TrimSpace(in.ExternalID),
		EmailVerified:  true,
		IsActive:       in.Active,
	}
	if err := s.Repo.CreateUser(user); err != nil {
		if isUniqueViolation(err) {
			return nil, statusError(409, "uniqueness", "A user with this userName already exists in the organisation")
		}
		return nil, statusError(500, "", "Failed to create user")
	}
	s.audit(organizationID, actor, "scim_user_created", user.ID, map[string]interface{}{
		"email": user.Email, "active": user.IsActive,
	})
	return user, nil
}

// UpdateUser replaces the mapped identity attributes and handles active transitions.
func (s *Service) UpdateUser(organizationID, id string, upd UserUpdate, actor string) (*models.User, error) {
	email, err := normalizeEmail(upd.Email)
	if err != nil {
		return nil, statusError(400, "invalidValue", "A valid userName/email is required")
	}
	user, err := s.GetUser(organizationID, id)
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(user.Email, email) {
		if existing, findErr := s.Repo.GetUserByEmail(organizationID, email); findErr == nil && existing.ID != user.ID {
			return nil, statusError(409, "uniqueness", "A user with this userName already exists in the organisation")
		} else if findErr != nil && !stderrors.Is(findErr, gorm.ErrRecordNotFound) {
			return nil, statusError(500, "", "Failed to check existing user")
		}
		user.Email = email
	}
	previousActive := user.IsActive
	user.Name = displayName(upd.DisplayName, upd.FirstName, upd.LastName)
	user.FirstName = strings.TrimSpace(upd.FirstName)
	user.LastName = strings.TrimSpace(upd.LastName)
	user.SCIMExternalID = strings.TrimSpace(upd.ExternalID)
	user.IsActive = upd.Active
	if err := s.Repo.SaveUser(user); err != nil {
		if isUniqueViolation(err) {
			return nil, statusError(409, "uniqueness", "A user with this userName already exists in the organisation")
		}
		return nil, statusError(500, "", "Failed to update user")
	}
	if previousActive && !user.IsActive {
		s.revokeUserAccess(user.ID.String())
	}
	s.audit(organizationID, actor, "scim_user_updated", user.ID, map[string]interface{}{
		"email": user.Email, "active": user.IsActive,
	})
	return user, nil
}

// DeleteUser soft-deprovisions the identity: deactivate, revoke sessions/trusted devices
// and remove direct memberships and team memberships, keeping the user row for audit.
func (s *Service) DeleteUser(organizationID, id, actor string) error {
	user, err := s.GetUser(organizationID, id)
	if err != nil {
		return err
	}
	if user.IsActive {
		user.IsActive = false
		if saveErr := s.Repo.SaveUser(user); saveErr != nil {
			return statusError(500, "", "Failed to deactivate user")
		}
	}
	s.revokeUserAccess(user.ID.String())
	if err := s.Repo.DeleteUserMemberships(user.ID.String()); err != nil {
		return statusError(500, "", "Failed to remove memberships")
	}
	s.audit(organizationID, actor, "scim_user_deprovisioned", user.ID, map[string]interface{}{
		"email": user.Email,
	})
	return nil
}

// revokeUserAccess revokes sessions/tokens, clears RBAC caches and trusted devices for
// every application the user can access.
func (s *Service) revokeUserAccess(userID string) {
	appIDs, err := s.Repo.GetAppIDsForUser(userID)
	if err != nil {
		return
	}
	s.revokeUserForApps(userID, appIDs)
	_ = s.Repo.DeleteTrustedDevices(userID)
}

func (s *Service) revokeUserForApps(userID string, appIDs []string) {
	ttl := 30 * 24 * time.Hour
	for _, appID := range appIDs {
		if s.RBAC != nil {
			s.RBAC.InvalidateCache(appID, userID)
		}
		_ = redis.DeleteAllUserSessions(appID, userID, "")
		_ = redis.BlacklistAllUserTokens(appID, userID, ttl)
	}
}

// ─── Groups → teams ─────────────────────────────────────────────────────────────

func (s *Service) ListTeams(organizationID string, q GroupQuery, startIndex, count int, sortBy, sortOrder string) ([]models.Team, int, error) {
	return s.Repo.ListTeams(organizationID, q, startIndex, count, sortBy, sortOrder)
}

func (s *Service) GetTeam(organizationID, id string) (*models.Team, error) {
	team, err := s.Repo.GetTeamByID(organizationID, id)
	if err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, statusError(404, "", "Group not found")
		}
		return nil, statusError(500, "", "Failed to load group")
	}
	return team, nil
}

func (s *Service) CreateTeam(organizationID, name, externalID string, memberIDs []string, actor string) (*models.Team, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, statusError(400, "invalidValue", "displayName is required")
	}
	exists, err := s.Repo.TeamNameExists(organizationID, name, "")
	if err != nil {
		return nil, statusError(500, "", "Failed to check group name")
	}
	if exists {
		return nil, statusError(409, "uniqueness", "A group with this displayName already exists")
	}
	orgID, parseErr := uuid.Parse(organizationID)
	if parseErr != nil {
		return nil, statusError(400, "invalidValue", "Invalid organisation")
	}
	members, err := s.validateMemberIDs(organizationID, memberIDs)
	if err != nil {
		return nil, err
	}
	team := &models.Team{
		OrganizationID: orgID,
		Name:           name,
		SCIMExternalID: strings.TrimSpace(externalID),
	}
	if err := s.Repo.CreateTeam(team); err != nil {
		if isUniqueViolation(err) {
			return nil, statusError(409, "uniqueness", "A group with this displayName already exists")
		}
		return nil, statusError(500, "", "Failed to create group")
	}
	if err := s.Repo.SetTeamMembers(team.ID.String(), members); err != nil {
		_ = s.Repo.DeleteTeam(team.ID.String())
		return nil, statusError(500, "", "Failed to add group members")
	}
	s.audit(organizationID, actor, "scim_group_created", uuid.Nil, map[string]interface{}{
		"team_id": team.ID.String(), "display_name": team.Name, "member_count": len(members),
	})
	return team, nil
}

func (s *Service) UpdateTeam(organizationID, id, name, externalID string, memberIDs []string, actor string) (*models.Team, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, statusError(400, "invalidValue", "displayName is required")
	}
	team, err := s.GetTeam(organizationID, id)
	if err != nil {
		return nil, err
	}
	exists, nameErr := s.Repo.TeamNameExists(organizationID, name, id)
	if nameErr != nil {
		return nil, statusError(500, "", "Failed to check group name")
	}
	if exists {
		return nil, statusError(409, "uniqueness", "A group with this displayName already exists")
	}
	members, memberErr := s.validateMemberIDs(organizationID, memberIDs)
	if memberErr != nil {
		return nil, memberErr
	}
	oldMembers, _ := s.Repo.TeamMemberIDs(id)
	appIDs, _ := s.Repo.TeamRoleAppIDs(id)
	if err := s.Repo.UpdateTeam(id, name, strings.TrimSpace(externalID)); err != nil {
		if isUniqueViolation(err) {
			return nil, statusError(409, "uniqueness", "A group with this displayName already exists")
		}
		return nil, statusError(500, "", "Failed to update group")
	}
	if err := s.Repo.SetTeamMembers(id, members); err != nil {
		return nil, statusError(500, "", "Failed to update group members")
	}
	s.revokeRemovedMembers(oldMembers, members, appIDs)
	team.Name = name
	team.SCIMExternalID = strings.TrimSpace(externalID)
	s.audit(organizationID, actor, "scim_group_updated", uuid.Nil, map[string]interface{}{
		"team_id": team.ID.String(), "display_name": team.Name, "member_count": len(members),
		"member_count_changed": len(members) - len(oldMembers),
	})
	return team, nil
}

func (s *Service) DeleteTeam(organizationID, id, actor string) error {
	team, err := s.GetTeam(organizationID, id)
	if err != nil {
		return err
	}
	members, _ := s.Repo.TeamMemberIDs(id)
	appIDs, _ := s.Repo.TeamRoleAppIDs(id)
	if err := s.Repo.DeleteTeam(id); err != nil {
		return statusError(500, "", "Failed to delete group")
	}
	for _, member := range members {
		s.revokeIfNoRemainingAccess(member.String(), appIDs)
	}
	s.audit(organizationID, actor, "scim_group_deleted", uuid.Nil, map[string]interface{}{
		"team_id": team.ID.String(), "display_name": team.Name, "member_count": len(members),
	})
	return nil
}

func (s *Service) TeamMembers(teamID string) ([]GroupMemberInfo, error) {
	return s.Repo.TeamMembers(teamID)
}

func (s *Service) validateMemberIDs(organizationID string, memberIDs []string) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]bool, len(memberIDs))
	result := make([]uuid.UUID, 0, len(memberIDs))
	for _, raw := range memberIDs {
		userID, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return nil, statusError(400, "invalidValue", "Group members must be user ids")
		}
		if seen[userID] {
			continue
		}
		belongs, belongErr := s.Repo.UserBelongsToOrganization(userID.String(), organizationID)
		if belongErr != nil {
			return nil, statusError(500, "", "Failed to validate group members")
		}
		if !belongs {
			return nil, statusError(400, "invalidValue", "Group member is not a user of this organisation")
		}
		seen[userID] = true
		result = append(result, userID)
	}
	return result, nil
}

func (s *Service) revokeRemovedMembers(oldMembers, newMembers []uuid.UUID, appIDs []string) {
	stillMember := make(map[uuid.UUID]bool, len(newMembers))
	for _, id := range newMembers {
		stillMember[id] = true
	}
	for _, old := range oldMembers {
		if stillMember[old] {
			continue
		}
		s.revokeIfNoRemainingAccess(old.String(), appIDs)
	}
}

// revokeIfNoRemainingAccess revokes sessions/tokens only for applications where the user
// no longer has direct or team-granted access after a group membership change.
func (s *Service) revokeIfNoRemainingAccess(userID string, appIDs []string) {
	revoked := false
	for _, appID := range appIDs {
		stillHasAccess, err := s.Repo.UserHasApplicationAccess(userID, appID)
		if err != nil || stillHasAccess {
			continue
		}
		s.revokeUserForApps(userID, []string{appID})
		revoked = true
	}
	if revoked {
		if remaining, err := s.Repo.GetAppIDsForUser(userID); err == nil && len(remaining) == 0 {
			_ = s.Repo.DeleteTrustedDevices(userID)
		}
	}
}

// ─── Helpers ────────────────────────────────────────────────────────────────────

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", stderrors.New("empty email")
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(addr.Address, email) {
		return "", stderrors.New("invalid email")
	}
	return email, nil
}

func displayName(display, first, last string) string {
	if strings.TrimSpace(display) != "" {
		return strings.TrimSpace(display)
	}
	return strings.TrimSpace(strings.TrimSpace(first) + " " + strings.TrimSpace(last))
}

func isUniqueViolation(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate key") || strings.Contains(msg, "unique constraint")
}

// RecordFailure writes a safe SCIM failure activity entry. It records only the operation,
// HTTP status, SCIM error type and actor label; request bodies, query values and tokens are
// deliberately excluded.
func (s *Service) RecordFailure(organizationID uuid.UUID, actor, operation string, err error) {
	logService := log.GetLogService()
	if logService == nil || s == nil || s.Repo == nil {
		return
	}
	appIDStr, repoErr := s.Repo.GetFirstAppIDForOrganization(organizationID.String())
	if repoErr != nil {
		return
	}
	appID, parseErr := uuid.Parse(appIDStr)
	if parseErr != nil {
		return
	}
	status := 500
	scimType := ""
	if apiErr, ok := err.(*APIError); ok {
		status = apiErr.Status
		scimType = apiErr.SCIMType
	}
	payload := map[string]interface{}{
		"source": "scim", "actor": actor, "action": "scim_request_failed",
		"operation": operation, "status": status, "scim_type": scimType,
	}
	logService.LogActivity(appID, uuid.Nil, "SCIM_OPERATION_FAILED", "", "", payload)
}

// audit writes an ADMIN_ACTION activity entry stamped with the org's first application
// (activity logs are app-scoped rows with an organisation id) and SCIM actor metadata.
func (s *Service) audit(organizationID, actor, action string, target uuid.UUID, details map[string]interface{}) {
	logService := log.GetLogService()
	if logService == nil {
		return
	}
	appIDStr, err := s.Repo.GetFirstAppIDForOrganization(organizationID)
	if err != nil {
		return
	}
	appID, err := uuid.Parse(appIDStr)
	if err != nil {
		return
	}
	payload := map[string]interface{}{
		"source": "scim",
		"actor":  actor,
		"action": action,
	}
	for k, v := range details {
		payload[k] = v
	}
	logService.LogActivity(appID, target, "ADMIN_ACTION", "", "", payload)
}
