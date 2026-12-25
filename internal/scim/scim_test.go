package scim

import (
	"encoding/json"
	"testing"
)

func TestParseUserFilterSubset(t *testing.T) {
	q, err := parseUserFilter(`userName eq "Alice@example.com" and active eq true`)
	if err != nil {
		t.Fatalf("unexpected filter error: %v", err)
	}
	if q.Email != "Alice@example.com" || q.EmailOp != "eq" || q.Active == nil || !*q.Active {
		t.Fatalf("unexpected parsed filter: %+v", q)
	}
	if _, err := parseUserFilter(`userName eq "a" or active eq true`); err == nil {
		t.Fatal("expected or filter to be rejected")
	}
	if _, err := parseUserFilter(`displayName co "alice"`); err != nil {
		t.Fatalf("displayName co should be supported: %v", err)
	}
	if _, err := parseUserFilter(`unknownAttr eq "x"`); err == nil {
		t.Fatal("expected unsupported attribute to be rejected")
	}
	if _, err := parseUserFilter(`active eq "notabool"`); err == nil {
		t.Fatal("expected invalid active boolean to be rejected")
	}
}

func TestGroupFilterSubset(t *testing.T) {
	q, err := parseGroupFilter(`displayName eq "Engineering" and externalId eq "grp-1"`)
	if err != nil {
		t.Fatalf("unexpected group filter error: %v", err)
	}
	if q.DisplayName != "Engineering" || q.ExternalID != "grp-1" {
		t.Fatalf("unexpected group filter: %+v", q)
	}
}

func TestApplyUserPatchOperation(t *testing.T) {
	state := userRequest{UserName: "old@example.com", Active: boolPtr(true), Name: &SCIMName{GivenName: "Old"}}
	ops := []PatchOperation{
		{Op: "replace", Path: "name.givenName", Value: json.RawMessage(`"New"`)},
		{Op: "replace", Path: "active", Value: json.RawMessage(`false`)},
		{Op: "replace", Path: `emails[type eq "work"].value`, Value: json.RawMessage(`"new@example.com"`)},
		{Op: "replace", Path: "externalId", Value: json.RawMessage(`"ext-1"`)},
	}
	for _, op := range ops {
		if err := applyUserPatchOperation(&state, op); err != nil {
			t.Fatalf("apply %s/%s: %v", op.Op, op.Path, err)
		}
	}
	if state.Name.GivenName != "New" || state.Active == nil || *state.Active || state.UserName != "new@example.com" || state.ExternalID != "ext-1" {
		t.Fatalf("unexpected patched state: %+v", state)
	}
	if err := applyUserPatchOperation(&state, PatchOperation{Op: "replace", Path: "userName", Value: json.RawMessage(`"x"`)}); err != nil {
		t.Fatalf("replace userName: %v", err)
	}
	if err := applyUserPatchOperation(&state, PatchOperation{Op: "remove", Path: "userName"}); err == nil {
		t.Fatal("expected removing userName to be rejected")
	}
}

func TestApplyGroupMemberPatch(t *testing.T) {
	current := []string{"u1", "u2"}
	if got := applyGroupMemberPatch(current, []string{"u2", "u3"}, "add", true); len(got) != 3 {
		t.Fatalf("add: %v", got)
	}
	if got := applyGroupMemberPatch(current, []string{"u2"}, "remove", true); len(got) != 1 || got[0] != "u1" {
		t.Fatalf("remove: %v", got)
	}
	if got := applyGroupMemberPatch(current, []string{"u9"}, "replace", true); len(got) != 1 || got[0] != "u9" {
		t.Fatalf("replace: %v", got)
	}
	if got := applyGroupMemberPatch(current, nil, "remove", true); len(got) != 0 {
		t.Fatalf("remove all: %v", got)
	}
}

func boolPtr(value bool) *bool { return &value }
