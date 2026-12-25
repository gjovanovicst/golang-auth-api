package admin

import (
	"time"

	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// UserAppMembershipItem is a direct application membership of an organisation user.
type UserAppMembershipItem struct {
	AppID     uuid.UUID `json:"app_id"`
	AppName   string    `json:"app_name"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// UserTeamAccessItem is application access a user inherits through a team role grant.
type UserTeamAccessItem struct {
	AppID    uuid.UUID `json:"app_id"`
	AppName  string    `json:"app_name"`
	TeamID   uuid.UUID `json:"team_id"`
	TeamName string    `json:"team_name"`
	RoleID   uuid.UUID `json:"role_id"`
	RoleName string    `json:"role_name"`
}

// GetUserOrganizationID returns the organisation of a user.
func (r *Repository) GetUserOrganizationID(userID string) (uuid.UUID, error) {
	var organizationIDStr string
	err := r.DB.Raw(`SELECT organization_id::text FROM users WHERE id = ?`, userID).Scan(&organizationIDStr).Error
	if err != nil {
		return uuid.Nil, err
	}
	if organizationIDStr == "" {
		return uuid.Nil, gorm.ErrRecordNotFound
	}
	return uuid.Parse(organizationIDStr)
}

// ListUserAppMemberships lists a user's direct application memberships.
func (r *Repository) ListUserAppMemberships(userID string) ([]UserAppMembershipItem, error) {
	var items []UserAppMembershipItem
	err := r.DB.Table("user_app_memberships").
		Select(`user_app_memberships.app_id, applications.name AS app_name,
			user_app_memberships.source, user_app_memberships.created_at`).
		Joins("JOIN applications ON applications.id = user_app_memberships.app_id").
		Where("user_app_memberships.user_id = ?", userID).
		Order("applications.name ASC").
		Scan(&items).Error
	return items, err
}

// ListUserTeamAppAccess lists application access a user inherits through team role grants.
func (r *Repository) ListUserTeamAppAccess(userID string) ([]UserTeamAccessItem, error) {
	var items []UserTeamAccessItem
	err := r.DB.Table("team_roles").
		Select(`team_roles.app_id, applications.name AS app_name,
			teams.id AS team_id, teams.name AS team_name,
			team_roles.role_id, roles.name AS role_name`).
		Joins("JOIN team_members ON team_members.team_id = team_roles.team_id").
		Joins("JOIN teams ON teams.id = team_roles.team_id").
		Joins("JOIN applications ON applications.id = team_roles.app_id").
		Joins("JOIN roles ON roles.id = team_roles.role_id AND roles.app_id = team_roles.app_id").
		Where("team_members.user_id = ?", userID).
		Distinct().
		Order("applications.name ASC, teams.name ASC, roles.name ASC").
		Scan(&items).Error
	return items, err
}

// UserAppMembershipExists reports whether the user already has a direct membership.
func (r *Repository) UserAppMembershipExists(userID, appID string) (bool, error) {
	var count int64
	err := r.DB.Model(&models.UserAppMembership{}).
		Where("user_id = ? AND app_id = ?", userID, appID).
		Count(&count).Error
	return count > 0, err
}

// AddUserAppMembership adds a direct application membership for an org user.
func (r *Repository) AddUserAppMembership(userID, appID, source string) error {
	return r.DB.Create(&models.UserAppMembership{
		UserID: uuid.MustParse(userID),
		AppID:  uuid.MustParse(appID),
		Source: source,
	}).Error
}

// RemoveUserAppMembership deletes a direct application membership and returns whether a
// row was removed.
func (r *Repository) RemoveUserAppMembership(userID, appID string) (bool, error) {
	res := r.DB.Where("user_id = ? AND app_id = ?", userID, appID).
		Delete(&models.UserAppMembership{})
	return res.RowsAffected > 0, res.Error
}

// ListAccessibleAppIDs returns all app ids a user can access directly or through team
// role grants.
func (r *Repository) ListAccessibleAppIDs(userID string) ([]string, error) {
	var uuids []uuid.UUID
	err := r.DB.Raw(`SELECT DISTINCT app_id FROM (
		SELECT app_id FROM user_app_memberships WHERE user_id = ?
		UNION
		SELECT tr.app_id FROM team_members tm
		JOIN team_roles tr ON tr.team_id = tm.team_id
		WHERE tm.user_id = ?
	) access`, userID, userID).Scan(&uuids).Error
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(uuids))
	for _, id := range uuids {
		ids = append(ids, id.String())
	}
	return ids, nil
}

// UserHasAppAccess reports whether a user can access an application through a direct
// membership or a team role grant. This is the effective-access primitive the org
// identity auth switch will use.
func (r *Repository) UserHasAppAccess(userID, appID string) (bool, error) {
	var direct int64
	if err := r.DB.Model(&models.UserAppMembership{}).
		Where("user_id = ? AND app_id = ?", userID, appID).
		Count(&direct).Error; err != nil {
		return false, err
	}
	if direct > 0 {
		return true, nil
	}
	var team int64
	err := r.DB.Table("team_members").
		Joins("JOIN team_roles ON team_roles.team_id = team_members.team_id").
		Joins("JOIN roles ON roles.id = team_roles.role_id AND roles.app_id = team_roles.app_id").
		Where("team_members.user_id = ? AND team_roles.app_id = ?", userID, appID).
		Count(&team).Error
	return team > 0, err
}
