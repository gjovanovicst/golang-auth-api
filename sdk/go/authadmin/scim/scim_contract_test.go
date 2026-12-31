//go:build contract

package scim

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gjovanovicst/golang-auth-api/sdk/go/authadmin"
)

// TestSCIMContract provisions and cleans up users/groups in a disposable SCIM-enabled
// organisation. It uses the repository test ADMIN_API_KEY to obtain a short-lived SCIM
// token; no hosted IdP or production credentials are involved.
func TestSCIMContract(t *testing.T) {
	baseURL := os.Getenv("BASE_URL")
	adminKey := os.Getenv("ADMIN_API_KEY")
	if baseURL == "" || adminKey == "" {
		t.Skip("set BASE_URL and ADMIN_API_KEY to run the SCIM live contract")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminClient, err := authadmin.New(baseURL, adminKey)
	if err != nil {
		t.Fatalf("new admin client: %v", err)
	}
	organization, err := adminClient.CreateOrganization(ctx, authadmin.CreateOrganizationRequest{
		Name:        fmt.Sprintf("sdk-scim-%d", time.Now().UnixNano()),
		Description: "disposable SDK SCIM contract organization",
	})
	if err != nil {
		t.Fatalf("create disposable organization: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = adminClient.DeleteOrganization(cleanupCtx, organization.ID)
	})
	orgClient := adminClient.WithOrganization(organization.ID)
	createdToken, err := orgClient.CreateSCIMToken(ctx, authadmin.CreateSCIMTokenRequest{Label: "sdk-scim-contract"})
	if err != nil {
		t.Fatalf("create disposable SCIM token: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = orgClient.RevokeSCIMToken(cleanupCtx, createdToken.ID)
	})

	client, err := New(baseURL, createdToken.Token)
	if err != nil {
		t.Fatalf("new SCIM client: %v", err)
	}

	// Discovery.
	config, err := client.ServiceProviderConfig(ctx)
	if err != nil {
		t.Fatalf("ServiceProviderConfig: %v", err)
	}
	if !config.Patch.Supported || config.Bulk.Supported {
		t.Fatalf("server discovery mismatch: patch=%v bulk=%v", config.Patch.Supported, config.Bulk.Supported)
	}
	if _, err := client.ResourceTypes(ctx); err != nil {
		t.Fatalf("ResourceTypes: %v", err)
	}
	if _, err := client.Schemas(ctx); err != nil {
		t.Fatalf("Schemas: %v", err)
	}

	// Users: create, list, search, get, replace, patch and delete.
	email := fmt.Sprintf("scim-contract-%d@example.com", time.Now().UnixNano())
	user, err := client.CreateUser(ctx, UserInput{
		UserName:    email,
		DisplayName: "SCIM Contract",
		Name:        &Name{GivenName: "SCIM", FamilyName: "Contract"},
		Emails:      []Email{{Value: email, Type: "work", Primary: true}},
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if user.ID == "" || user.UserName != email {
		t.Fatalf("created user = %+v", user)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = client.DeleteUser(cleanupCtx, user.ID)
	})

	filter := fmt.Sprintf("userName eq %q", email)
	listed, err := client.ListUsers(ctx, ListOptions{Filter: filter, Count: 10})
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if listed.TotalResults != 1 || len(listed.Resources) != 1 || listed.Resources[0].ID != user.ID {
		t.Fatalf("ListUsers result = %+v", listed)
	}
	count := 10
	searched, err := client.SearchUsers(ctx, SearchRequest{Filter: filter, Count: &count})
	if err != nil {
		t.Fatalf("SearchUsers: %v", err)
	}
	if searched.TotalResults != 1 || len(searched.Resources) != 1 {
		t.Fatalf("SearchUsers result = %+v", searched)
	}
	if _, err := client.GetUser(ctx, user.ID); err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	active := true
	replaced, err := client.ReplaceUser(ctx, user.ID, UserInput{
		UserName:    email,
		DisplayName: "SCIM Contract Updated",
		Name:        &Name{GivenName: "SCIM", FamilyName: "Updated"},
		Emails:      []Email{{Value: email, Type: "work", Primary: true}},
		Active:      &active,
	})
	if err != nil {
		t.Fatalf("ReplaceUser: %v", err)
	}
	if replaced.DisplayName != "SCIM Contract Updated" {
		t.Fatalf("replaced displayName = %q", replaced.DisplayName)
	}
	patchedUser, err := client.PatchUser(ctx, user.ID, []PatchOperation{
		{Op: "replace", Path: "displayName", Value: "SCIM Contract Patched"},
	})
	if err != nil {
		t.Fatalf("PatchUser: %v", err)
	}
	if patchedUser.DisplayName != "SCIM Contract Patched" {
		t.Fatalf("patched displayName = %q", patchedUser.DisplayName)
	}

	// Groups: create, list, search, get, replace, patch and delete.
	group, err := client.CreateGroup(ctx, GroupInput{
		DisplayName: fmt.Sprintf("scim-group-%d", time.Now().UnixNano()),
		Members:     []Member{{Value: user.ID}},
	})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanupCancel()
		_ = client.DeleteGroup(cleanupCtx, group.ID)
	})
	if len(group.Members) != 1 || group.Members[0].Value != user.ID {
		t.Fatalf("created group = %+v", group)
	}
	groupFilter := fmt.Sprintf("displayName eq %q", group.DisplayName)
	groups, err := client.ListGroups(ctx, ListOptions{Filter: groupFilter, Count: 10})
	if err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	if groups.TotalResults != 1 || len(groups.Resources) != 1 || groups.Resources[0].ID != group.ID {
		t.Fatalf("ListGroups result = %+v", groups)
	}
	if _, err := client.SearchGroups(ctx, SearchRequest{Filter: groupFilter, Count: &count}); err != nil {
		t.Fatalf("SearchGroups: %v", err)
	}
	if _, err := client.GetGroup(ctx, group.ID); err != nil {
		t.Fatalf("GetGroup: %v", err)
	}
	replacedGroup, err := client.ReplaceGroup(ctx, group.ID, GroupInput{
		DisplayName: group.DisplayName + "-updated",
		Members:     []Member{{Value: user.ID}},
	})
	if err != nil {
		t.Fatalf("ReplaceGroup: %v", err)
	}
	if replacedGroup.DisplayName != group.DisplayName+"-updated" {
		t.Fatalf("replaced group displayName = %q", replacedGroup.DisplayName)
	}
	patchedGroup, err := client.PatchGroup(ctx, group.ID, []PatchOperation{
		{Op: "replace", Path: "displayName", Value: group.DisplayName + "-patched"},
	})
	if err != nil {
		t.Fatalf("PatchGroup: %v", err)
	}
	if patchedGroup.DisplayName != group.DisplayName+"-patched" {
		t.Fatalf("patched group displayName = %q", patchedGroup.DisplayName)
	}

	if err := client.DeleteGroup(ctx, group.ID); err != nil {
		t.Fatalf("DeleteGroup: %v", err)
	}
	if err := client.DeleteUser(ctx, user.ID); err != nil {
		t.Fatalf("DeleteUser: %v", err)
	}
}
