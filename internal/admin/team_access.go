package admin

import (
	"github.com/gjovanovicst/auth_api/internal/rbac"
	"github.com/gjovanovicst/auth_api/internal/redis"
	"github.com/google/uuid"
)

// invalidateUserAppAccess drops the RBAC cache and revokes the user's sessions in one
// application after their inherited team access changed.
func invalidateUserAppAccess(rbacService *rbac.Service, appID, userID string) {
	if rbacService != nil {
		rbacService.InvalidateCache(appID, userID)
	}
	_ = redis.DeleteAllUserSessions(appID, userID, "")
}

// invalidateUsersForApps drops access for the given users across applications.
func invalidateUsersForApps(rbacService *rbac.Service, userIDs []uuid.UUID, appIDs []string) {
	for _, userID := range userIDs {
		for _, appID := range appIDs {
			invalidateUserAppAccess(rbacService, appID, userID.String())
		}
	}
}

// invalidateTeamMembersAccess invalidates every member of a team for the given apps.
func invalidateTeamMembersAccess(rbacService *rbac.Service, repo *Repository, teamID string, appIDs []string) {
	members, err := repo.ListTeamMemberIDs(teamID)
	if err != nil {
		return
	}
	invalidateUsersForApps(rbacService, members, appIDs)
}

// invalidateTeamMemberForTeamApps invalidates one user across all apps the team grants
// roles on.
func invalidateTeamMemberForTeamApps(rbacService *rbac.Service, repo *Repository, teamID string, userID uuid.UUID) {
	appIDs, err := repo.ListTeamRoleAppIDs(teamID)
	if err != nil {
		return
	}
	invalidateUsersForApps(rbacService, []uuid.UUID{userID}, appIDs)
}
