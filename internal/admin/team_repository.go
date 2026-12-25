package admin

import (
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TeamListItem is a team row with its organization and aggregate counts.
type TeamListItem struct {
	ID               uuid.UUID `json:"id"`
	OrganizationID   uuid.UUID `json:"organization_id"`
	OrganizationName string    `json:"organization_name"`
	Name             string    `json:"name"`
	Description      string    `json:"description"`
	MemberCount      int64     `json:"member_count"`
	RoleCount        int64     `json:"role_count"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// TeamMemberItem is a team member with user and application labels.
type TeamMemberItem struct {
	UserID  uuid.UUID `json:"user_id"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	AppID   uuid.UUID `json:"app_id"`
	AppName string    `json:"app_name"`
	AddedAt time.Time `json:"added_at"`
}

// TeamRoleItem is a team role grant with application and role labels.
type TeamRoleItem struct {
	AppID      uuid.UUID `json:"app_id"`
	AppName    string    `json:"app_name"`
	RoleID     uuid.UUID `json:"role_id"`
	RoleName   string    `json:"role_name"`
	AssignedAt time.Time `json:"assigned_at"`
}

// OrganizationUserOption is a user that can be added to a team of the organization.
type OrganizationUserOption struct {
	ID      uuid.UUID `json:"id"`
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	AppID   uuid.UUID `json:"app_id"`
	AppName string    `json:"app_name"`
}

// ListTeams returns paginated teams, optionally scoped to one organization and a name
// search.
func (r *Repository) ListTeams(organizationID, search string, page, pageSize int) ([]TeamListItem, int64, error) {
	var total int64
	countQuery := r.DB.Model(&models.Team{})
	if organizationID != "" {
		countQuery = countQuery.Where("organization_id = ?", organizationID)
	}
	if search != "" {
		countQuery = countQuery.Where("name ILIKE ?", "%"+search+"%")
	}
	if err := countQuery.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var items []TeamListItem
	query := r.DB.Model(&models.Team{}).
		Select(`teams.id, teams.organization_id, organizations.name AS organization_name,
			teams.name, teams.description, teams.created_at, teams.updated_at,
			(SELECT COUNT(*) FROM team_members WHERE team_members.team_id = teams.id) AS member_count,
			(SELECT COUNT(*) FROM team_roles WHERE team_roles.team_id = teams.id) AS role_count`).
		Joins("JOIN organizations ON organizations.id = teams.organization_id")
	if organizationID != "" {
		query = query.Where("teams.organization_id = ?", organizationID)
	}
	if search != "" {
		query = query.Where("teams.name ILIKE ?", "%"+search+"%")
	}
	offset := (page - 1) * pageSize
	if err := query.Order("teams.name ASC").Offset(offset).Limit(pageSize).Scan(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// GetTeamByID loads a team by id.
func (r *Repository) GetTeamByID(id string) (*models.Team, error) {
	var team models.Team
	if err := r.DB.First(&team, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &team, nil
}

// GetTeamByName looks up a team by organization and name.
func (r *Repository) GetTeamByName(organizationID, name string) (*models.Team, error) {
	var team models.Team
	if err := r.DB.Where("organization_id = ? AND name = ?", organizationID, name).First(&team).Error; err != nil {
		return nil, err
	}
	return &team, nil
}

// CreateTeam inserts a team.
func (r *Repository) CreateTeam(team *models.Team) error {
	return r.DB.Create(team).Error
}

// UpdateTeam updates a team's name and description.
func (r *Repository) UpdateTeam(id, name, description string) error {
	return r.DB.Model(&models.Team{}).Where("id = ?", id).Updates(map[string]interface{}{
		"name":        name,
		"description": description,
	}).Error
}

// DeleteTeam removes a team and its memberships/role grants explicitly, so it is safe on
// AutoMigrate-only databases as well as migrated ones.
func (r *Repository) DeleteTeam(id string) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("team_id = ?", id).Delete(&models.TeamRole{}).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id = ?", id).Delete(&models.TeamMember{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&models.Team{}).Error
	})
}

// ListTeamMembers returns the members of a team with their user and accessible
// application labels.
func (r *Repository) ListTeamMembers(teamID string) ([]TeamMemberItem, error) {
	var items []TeamMemberItem
	err := r.DB.Table("team_members").
		Select(`team_members.user_id, users.email, users.name,
			COALESCE((SELECT access.app_id FROM (
				SELECT m.app_id FROM user_app_memberships m WHERE m.user_id = users.id
				UNION
				SELECT tr.app_id FROM team_members tm2
				JOIN team_roles tr ON tr.team_id = tm2.team_id
				WHERE tm2.user_id = users.id
			) access LIMIT 1), '00000000-0000-0000-0000-000000000000'::uuid) AS app_id,
			COALESCE((SELECT string_agg(DISTINCT a.name, ', ' ORDER BY a.name)
				FROM (
					SELECT m.app_id FROM user_app_memberships m WHERE m.user_id = users.id
					UNION
					SELECT tr.app_id FROM team_members tm2
					JOIN team_roles tr ON tr.team_id = tm2.team_id
					WHERE tm2.user_id = users.id
				) access
				JOIN applications a ON a.id = access.app_id), '') AS app_name,
			team_members.added_at`).
		Joins("JOIN users ON users.id = team_members.user_id").
		Where("team_members.team_id = ?", teamID).
		Order("users.email ASC").
		Scan(&items).Error
	return items, err
}

// TeamMemberExists reports whether a user is already a member of the team.
func (r *Repository) TeamMemberExists(teamID, userID string) (bool, error) {
	var count int64
	err := r.DB.Model(&models.TeamMember{}).
		Where("team_id = ? AND user_id = ?", teamID, userID).
		Count(&count).Error
	return count > 0, err
}

// AddTeamMember adds a user to a team.
func (r *Repository) AddTeamMember(teamID, userID uuid.UUID) error {
	return r.DB.Create(&models.TeamMember{TeamID: teamID, UserID: userID}).Error
}

// RemoveTeamMember removes a user from a team.
func (r *Repository) RemoveTeamMember(teamID, userID uuid.UUID) error {
	return r.DB.Where("team_id = ? AND user_id = ?", teamID, userID).
		Delete(&models.TeamMember{}).Error
}

// ListTeamMemberIDs returns the user ids of a team's members.
func (r *Repository) ListTeamMemberIDs(teamID string) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.DB.Model(&models.TeamMember{}).
		Where("team_id = ?", teamID).
		Pluck("user_id", &ids).Error
	return ids, err
}

// ListTeamRoles returns the role grants of a team with application and role labels.
func (r *Repository) ListTeamRoles(teamID string) ([]TeamRoleItem, error) {
	var items []TeamRoleItem
	err := r.DB.Table("team_roles").
		Select(`team_roles.app_id, applications.name AS app_name,
			team_roles.role_id, roles.name AS role_name, team_roles.assigned_at`).
		Joins("JOIN applications ON applications.id = team_roles.app_id").
		Joins("JOIN roles ON roles.id = team_roles.role_id").
		Where("team_roles.team_id = ?", teamID).
		Order("applications.name ASC, roles.name ASC").
		Scan(&items).Error
	return items, err
}

// TeamRoleExists reports whether a role is already granted to the team.
func (r *Repository) TeamRoleExists(teamID, appID, roleID string) (bool, error) {
	var count int64
	err := r.DB.Model(&models.TeamRole{}).
		Where("team_id = ? AND app_id = ? AND role_id = ?", teamID, appID, roleID).
		Count(&count).Error
	return count > 0, err
}

// AssignTeamRole grants an application role to a team.
func (r *Repository) AssignTeamRole(teamID, appID, roleID uuid.UUID) error {
	return r.DB.Create(&models.TeamRole{TeamID: teamID, AppID: appID, RoleID: roleID}).Error
}

// RemoveTeamRole removes an application role grant from a team.
func (r *Repository) RemoveTeamRole(teamID, appID, roleID uuid.UUID) error {
	return r.DB.Where("team_id = ? AND app_id = ? AND role_id = ?", teamID, appID, roleID).
		Delete(&models.TeamRole{}).Error
}

// ListTeamRoleAppIDs returns the distinct applications the team has role grants on.
func (r *Repository) ListTeamRoleAppIDs(teamID string) ([]string, error) {
	var uuids []uuid.UUID
	err := r.DB.Model(&models.TeamRole{}).
		Where("team_id = ?", teamID).
		Distinct("app_id").
		Pluck("app_id", &uuids).Error
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(uuids))
	for _, id := range uuids {
		ids = append(ids, id.String())
	}
	return ids, nil
}

// ListOrganizationUsers returns users of the organization for team member selection.
func (r *Repository) ListOrganizationUsers(organizationID string, limit int) ([]OrganizationUserOption, error) {
	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	var items []OrganizationUserOption
	err := r.DB.Table("users").
		Select(`users.id, users.email, users.name,
			COALESCE((SELECT m.app_id FROM user_app_memberships m WHERE m.user_id = users.id ORDER BY m.app_id LIMIT 1),
				'00000000-0000-0000-0000-000000000000'::uuid) AS app_id,
			COALESCE((SELECT string_agg(DISTINCT a.name, ', ' ORDER BY a.name)
				FROM user_app_memberships m JOIN applications a ON a.id = m.app_id
				WHERE m.user_id = users.id), '') AS app_name`).
		Where("users.organization_id = ?", organizationID).
		Order("users.email ASC").
		Limit(limit).
		Scan(&items).Error
	return items, err
}

// RoleBelongsToApp reports whether a role belongs to an application.
func (r *Repository) RoleBelongsToApp(roleID, appID string) (bool, error) {
	var count int64
	err := r.DB.Model(&models.Role{}).
		Where("id = ? AND app_id = ?", roleID, appID).
		Count(&count).Error
	return count > 0, err
}
