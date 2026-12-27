package scim

import (
	"fmt"
	"strings"
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Repository handles SCIM token and provisioning database operations.
type Repository struct {
	DB *gorm.DB
}

// NewRepository constructs a SCIM repository.
func NewRepository(db *gorm.DB) *Repository {
	return &Repository{DB: db}
}

// GroupMemberInfo is a team member with display labels.
type GroupMemberInfo struct {
	UserID uuid.UUID
	Email  string
	Name   string
}

// ─── SCIM tokens ───────────────────────────────────────────────────────────────

func (r *Repository) CreateToken(t *models.SCIMToken) error {
	return r.DB.Create(t).Error
}

func (r *Repository) ListTokens(organizationID string) ([]models.SCIMToken, error) {
	var tokens []models.SCIMToken
	err := r.DB.Where("organization_id = ?", organizationID).
		Order("created_at DESC").Find(&tokens).Error
	return tokens, err
}

func (r *Repository) GetTokenByID(id, organizationID string) (*models.SCIMToken, error) {
	var t models.SCIMToken
	if err := r.DB.Where("id = ? AND organization_id = ?", id, organizationID).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) GetActiveTokenByHash(hash string) (*models.SCIMToken, error) {
	var t models.SCIMToken
	if err := r.DB.Where("token_hash = ? AND revoked_at IS NULL", hash).First(&t).Error; err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *Repository) UpdateTokenHash(id, hash, prefix string) error {
	now := time.Now()
	return r.DB.Model(&models.SCIMToken{}).Where("id = ?", id).Updates(map[string]interface{}{
		"token_hash":   hash,
		"token_prefix": prefix,
		"last_used_at": nil,
		"revoked_at":   nil,
		"updated_at":   now,
	}).Error
}

func (r *Repository) RevokeToken(id, organizationID string) (bool, error) {
	now := time.Now()
	res := r.DB.Model(&models.SCIMToken{}).
		Where("id = ? AND organization_id = ? AND revoked_at IS NULL", id, organizationID).
		Updates(map[string]interface{}{"revoked_at": now, "updated_at": now})
	return res.RowsAffected > 0, res.Error
}

func (r *Repository) TouchTokenLastUsed(id string) error {
	return r.DB.Model(&models.SCIMToken{}).Where("id = ?", id).
		UpdateColumn("last_used_at", time.Now()).Error
}

// ─── Organisation users ────────────────────────────────────────────────────────

func (r *Repository) ListUsers(organizationID string, q UserQuery, startIndex, count int, sortBy, sortOrder string) ([]models.User, int, error) {
	query := r.DB.Model(&models.User{}).Where("users.organization_id = ?", organizationID)
	query = applyUserQuery(query, q)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	orderCol := userSortColumn(sortBy)
	order := "ASC"
	if strings.EqualFold(sortOrder, "descending") {
		order = "DESC"
	}
	offset := startIndex - 1
	if offset < 0 {
		offset = 0
	}
	var users []models.User
	if err := query.Order(orderCol + " " + order).Offset(offset).Limit(count).Find(&users).Error; err != nil {
		return nil, 0, err
	}
	return users, int(total), nil
}

func applyUserQuery(q *gorm.DB, f UserQuery) *gorm.DB {
	if f.ID != "" {
		q = applyStringCondition(q, "users.id::text", f.IDOp, f.ID)
	}
	if f.Email != "" {
		q = applyStringCondition(q, "lower(users.email)", f.EmailOp, strings.ToLower(f.Email))
	}
	if f.Active != nil {
		q = q.Where("users.is_active = ?", *f.Active)
	}
	if f.ExternalID != "" {
		q = applyStringCondition(q, "users.scim_external_id", f.ExternalIDOp, f.ExternalID)
	}
	if f.Name != "" {
		q = applyStringCondition(q, "users.name", f.NameOp, f.Name)
	}
	if f.FirstName != "" {
		q = applyStringCondition(q, "users.first_name", f.FirstNameOp, f.FirstName)
	}
	if f.LastName != "" {
		q = applyStringCondition(q, "users.last_name", f.LastNameOp, f.LastName)
	}
	return q
}

func applyStringCondition(q *gorm.DB, column, op, value string) *gorm.DB {
	switch strings.ToLower(op) {
	case "eq":
		return q.Where(column+" = ?", value)
	case "ne":
		return q.Where(column+" <> ?", value)
	case "co":
		return q.Where(column+" LIKE ?", "%"+value+"%")
	case "sw":
		return q.Where(column+" LIKE ?", value+"%")
	default:
		return q.Where(column+" = ?", value)
	}
}

func userSortColumn(sortBy string) string {
	switch strings.ToLower(sortBy) {
	case "username", "emails.value", "emails":
		return "users.email"
	case "displayname", "name.formatted":
		return "users.name"
	case "name.givenname":
		return "users.first_name"
	case "name.familyname":
		return "users.last_name"
	case "active":
		return "users.is_active"
	case "externalid":
		return "users.scim_external_id"
	case "id":
		return "users.id"
	default:
		return "users.created_at"
	}
}

func (r *Repository) GetUserByID(organizationID, id string) (*models.User, error) {
	var user models.User
	if err := r.DB.Where("id = ? AND organization_id = ?", id, organizationID).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) GetUserByEmail(organizationID, email string) (*models.User, error) {
	var user models.User
	if err := r.DB.Where("organization_id = ? AND lower(email) = lower(?)", organizationID, email).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *Repository) UserBelongsToOrganization(userID, organizationID string) (bool, error) {
	var count int64
	err := r.DB.Model(&models.User{}).Where("id = ? AND organization_id = ?", userID, organizationID).Count(&count).Error
	return count > 0, err
}

func (r *Repository) CreateUser(user *models.User) error {
	return r.DB.Create(user).Error
}

func (r *Repository) SaveUser(user *models.User) error {
	return r.DB.Save(user).Error
}

func (r *Repository) DeleteTrustedDevices(userID string) error {
	return r.DB.Where("user_id = ?", userID).Delete(&models.TrustedDevice{}).Error
}

func (r *Repository) DeleteUserMemberships(userID string) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userID).Delete(&models.UserAppMembership{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", userID).Delete(&models.TeamMember{}).Error
	})
}

func (r *Repository) GetAppIDsForUser(userID string) ([]string, error) {
	var ids []uuid.UUID
	err := r.DB.Raw(`SELECT DISTINCT app_id FROM (
		SELECT app_id FROM user_app_memberships WHERE user_id = ?
		UNION
		SELECT tr.app_id FROM team_members tm
		JOIN team_roles tr ON tr.team_id = tm.team_id
		WHERE tm.user_id = ?
	) access`, userID, userID).Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		result = append(result, id.String())
	}
	return result, nil
}

// UserHasApplicationAccess reports whether the user still has direct access or access
// through another team role grant for the application. It is used after SCIM group member
// removals so tokens/sessions are revoked only when no access path remains.
func (r *Repository) UserHasApplicationAccess(userID, appID string) (bool, error) {
	var count int64
	err := r.DB.Raw(`SELECT COUNT(*) FROM (
		SELECT 1 FROM user_app_memberships WHERE user_id = ? AND app_id = ?
		UNION ALL
		SELECT 1 FROM team_members tm
		JOIN team_roles tr ON tr.team_id = tm.team_id
		WHERE tm.user_id = ? AND tr.app_id = ?
	) access`, userID, appID, userID, appID).Scan(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *Repository) GetFirstAppIDForOrganization(organizationID string) (string, error) {
	var appID string
	err := r.DB.Raw(`SELECT applications.id::text
		FROM applications JOIN tenants ON tenants.id = applications.tenant_id
		WHERE tenants.organization_id = ?
		ORDER BY applications.name ASC LIMIT 1`, organizationID).Scan(&appID).Error
	if err != nil {
		return "", err
	}
	if appID == "" {
		return "", gorm.ErrRecordNotFound
	}
	return appID, nil
}

// ─── SCIM Groups → teams ────────────────────────────────────────────────────────

func (r *Repository) ListTeams(organizationID string, q GroupQuery, startIndex, count int, sortBy, sortOrder string) ([]models.Team, int, error) {
	query := r.DB.Model(&models.Team{}).Where("organization_id = ?", organizationID)
	if q.ID != "" {
		query = applyStringCondition(query, "teams.id::text", q.IDOp, q.ID)
	}
	if q.DisplayName != "" {
		query = applyStringCondition(query, "lower(teams.name)", q.DisplayNameOp, strings.ToLower(q.DisplayName))
	}
	if q.ExternalID != "" {
		query = applyStringCondition(query, "teams.scim_external_id", q.ExternalIDOp, q.ExternalID)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	orderCol := "teams.created_at"
	switch strings.ToLower(sortBy) {
	case "displayname":
		orderCol = "teams.name"
	case "externalid":
		orderCol = "teams.scim_external_id"
	case "id":
		orderCol = "teams.id"
	}
	order := "ASC"
	if strings.EqualFold(sortOrder, "descending") {
		order = "DESC"
	}
	offset := startIndex - 1
	if offset < 0 {
		offset = 0
	}
	var teams []models.Team
	if err := query.Order(orderCol + " " + order).Offset(offset).Limit(count).Find(&teams).Error; err != nil {
		return nil, 0, err
	}
	return teams, int(total), nil
}

func (r *Repository) GetTeamByID(organizationID, id string) (*models.Team, error) {
	var team models.Team
	if err := r.DB.Where("id = ? AND organization_id = ?", id, organizationID).First(&team).Error; err != nil {
		return nil, err
	}
	return &team, nil
}

func (r *Repository) GetTeamByName(organizationID, name string) (*models.Team, error) {
	var team models.Team
	if err := r.DB.Where("organization_id = ? AND name = ?", organizationID, name).First(&team).Error; err != nil {
		return nil, err
	}
	return &team, nil
}

func (r *Repository) TeamNameExists(organizationID, name, excludeID string) (bool, error) {
	q := r.DB.Model(&models.Team{}).Where("organization_id = ? AND lower(name) = lower(?)", organizationID, name)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var count int64
	err := q.Count(&count).Error
	return count > 0, err
}

func (r *Repository) CreateTeam(team *models.Team) error {
	return r.DB.Create(team).Error
}

func (r *Repository) UpdateTeam(teamID, name, externalID string) error {
	return r.DB.Model(&models.Team{}).Where("id = ?", teamID).Updates(map[string]interface{}{
		"name":             name,
		"scim_external_id": externalID,
	}).Error
}

func (r *Repository) DeleteTeam(teamID string) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("team_id = ?", teamID).Delete(&models.TeamRole{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", teamID).Delete(&models.TeamMember{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", teamID).Delete(&models.Team{}).Error
	})
}

func (r *Repository) TeamMembers(teamID string) ([]GroupMemberInfo, error) {
	var members []GroupMemberInfo
	err := r.DB.Table("team_members").
		Select("team_members.user_id, users.email, users.name").
		Joins("JOIN users ON users.id = team_members.user_id").
		Where("team_members.team_id = ?", teamID).
		Order("users.email ASC").
		Scan(&members).Error
	return members, err
}

func (r *Repository) TeamMemberIDs(teamID string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.DB.Model(&models.TeamMember{}).Where("team_id = ?", teamID).Pluck("user_id", &ids).Error
	return ids, err
}

func (r *Repository) SetTeamMembers(teamID string, userIDs []uuid.UUID) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("team_id = ?", teamID).Delete(&models.TeamMember{}).Error; err != nil {
			return err
		}
		for _, userID := range userIDs {
			if err := tx.Create(&models.TeamMember{TeamID: uuid.MustParse(teamID), UserID: userID}).Error; err != nil {
				return fmt.Errorf("add team member: %w", err)
			}
		}
		return nil
	})
}

func (r *Repository) TeamRoleAppIDs(teamID string) ([]string, error) {
	var ids []uuid.UUID
	err := r.DB.Model(&models.TeamRole{}).Where("team_id = ?", teamID).
		Distinct("app_id").Pluck("app_id", &ids).Error
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(ids))
	for _, id := range ids {
		result = append(result, id.String())
	}
	return result, nil
}
