//go:build contract

package authadmin

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// TestAdminContract exercises the admin client against a disposable organisation. It uses
// the repository's test ADMIN_API_KEY (never a production key) and cleans up the
// organisation and its team. The contract job runs it after the public SDK contract.
func TestAdminContract(t *testing.T) {
	baseURL := os.Getenv("BASE_URL")
	adminKey := os.Getenv("ADMIN_API_KEY")
	if baseURL == "" || adminKey == "" {
		t.Skip("set BASE_URL and ADMIN_API_KEY to run the admin live contract")
	}
	client, err := New(baseURL, adminKey)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	name := fmt.Sprintf("sdk-admin-%d", time.Now().UnixNano())
	organization, err := client.CreateOrganization(ctx, CreateOrganizationRequest{
		Name:        name,
		Description: "disposable SDK admin contract organization",
	})
	if err != nil {
		t.Fatalf("create disposable organization: %v", err)
	}
	organizationID := organization.ID
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = client.DeleteOrganization(cleanupCtx, organizationID)
	})

	if got, err := client.GetOrganization(ctx, organizationID); err != nil || got.ID != organizationID {
		t.Fatalf("get disposable organization: got=%+v err=%v", got, err)
	}
	updated, err := client.UpdateOrganization(ctx, organizationID, UpdateOrganizationRequest{
		Name:        name + "-updated",
		Description: "disposable SDK admin contract organization",
	})
	if err != nil || updated.Name != name+"-updated" {
		t.Fatalf("update disposable organization: got=%+v err=%v", updated, err)
	}
	if admins, err := client.ListOrganizationAdmins(ctx, organizationID); err != nil {
		t.Fatalf("list organization admins: %v", err)
	} else if admins.OrganizationID != organizationID {
		t.Fatalf("organization admins scope = %q, want %q", admins.OrganizationID, organizationID)
	}

	orgClient := client.WithOrganization(organizationID)
	teamName := "sdk-admin-team"
	team, err := orgClient.CreateTeam(ctx, CreateTeamRequest{Name: teamName})
	if err != nil {
		t.Fatalf("create disposable team: %v", err)
	}
	teamID := team.ID
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = orgClient.DeleteTeam(cleanupCtx, teamID)
	})
	if _, err := orgClient.GetTeam(ctx, teamID); err != nil {
		t.Fatalf("get disposable team: %v", err)
	}
	if _, err := orgClient.UpdateTeam(ctx, teamID, UpdateTeamRequest{Name: teamName + "-updated"}); err != nil {
		t.Fatalf("update disposable team: %v", err)
	}
	if _, err := orgClient.ListTeamMembers(ctx, teamID); err != nil {
		t.Fatalf("list disposable team members: %v", err)
	}
	if _, err := orgClient.ListTeamRoles(ctx, teamID); err != nil {
		t.Fatalf("list disposable team roles: %v", err)
	}
	if err := orgClient.DeleteTeam(ctx, teamID); err != nil {
		t.Fatalf("delete disposable team: %v", err)
	}

	createdToken, err := orgClient.CreateSCIMToken(ctx, CreateSCIMTokenRequest{Label: "sdk-admin-contract"})
	if err != nil {
		t.Fatalf("create disposable SCIM token: %v", err)
	}
	if createdToken.Token == "" || createdToken.ID == "" {
		t.Fatalf("create SCIM token returned incomplete data: %+v", createdToken.SCIMToken)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = orgClient.RevokeSCIMToken(cleanupCtx, createdToken.ID)
	})
	if _, err := orgClient.ListSCIMTokens(ctx); err != nil {
		t.Fatalf("list disposable SCIM tokens: %v", err)
	}
	rotatedToken, err := orgClient.RotateSCIMToken(ctx, createdToken.ID)
	if err != nil {
		t.Fatalf("rotate disposable SCIM token: %v", err)
	}
	if rotatedToken.Token == "" || rotatedToken.ID != createdToken.ID {
		t.Fatalf("rotate SCIM token returned incomplete data: %+v", rotatedToken.SCIMToken)
	}
	if err := orgClient.RevokeSCIMToken(ctx, createdToken.ID); err != nil {
		t.Fatalf("revoke disposable SCIM token: %v", err)
	}

	if _, err := orgClient.ListWebhookEndpoints(ctx, ListOptions{}); err != nil {
		t.Fatalf("list webhook endpoints for disposable organization: %v", err)
	}
}
