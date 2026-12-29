package scim

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/pkg/models"
	"github.com/gjovanovicst/auth_api/web"
	"github.com/google/uuid"
)

// Handler serves the SCIM 2.0 endpoints.
type Handler struct {
	Service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{Service: service}
}

type userRequest struct {
	Schemas     []string    `json:"schemas"`
	ExternalID  string      `json:"externalId"`
	UserName    string      `json:"userName"`
	DisplayName string      `json:"displayName"`
	Name        *SCIMName   `json:"name"`
	Emails      []SCIMEmail `json:"emails"`
	Active      *bool       `json:"active"`
}

type groupRequest struct {
	Schemas     []string     `json:"schemas"`
	ExternalID  string       `json:"externalId"`
	DisplayName string       `json:"displayName"`
	Members     []SCIMMember `json:"members"`
}

func scimOrganizationID(c *gin.Context) string {
	return c.GetString(web.SCIMOrganizationIDKey)
}

func scimActor(c *gin.Context) string {
	if label := c.GetString(web.SCIMTokenLabelKey); label != "" {
		return "scim:" + label
	}
	return "scim"
}

func scimVersion(updated time.Time) string {
	if updated.IsZero() {
		return ""
	}
	return fmt.Sprintf("W/\"%d\"", updated.UTC().UnixNano())
}

// checkIfMatch enforces an SCIM optimistic-locking precondition. A missing header keeps
// the historical last-write-wins behavior; a present header must match the resource's
// current ETag (strong/weak comparison) or be "*".
func checkIfMatch(c *gin.Context, updatedAt time.Time) error {
	header := strings.TrimSpace(c.GetHeader("If-Match"))
	if header == "" {
		return nil
	}
	current := scimVersion(updatedAt)
	currentWeak := strings.TrimPrefix(current, "W/")
	for _, part := range strings.Split(header, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" || candidate == current || strings.TrimPrefix(candidate, "W/") == currentWeak {
			return nil
		}
	}
	return statusError(http.StatusPreconditionFailed, "invalidVers", "Resource version does not match If-Match")
}

func searchPage(req SearchRequest) (startIndex, count int) {
	startIndex = 1
	count = 100
	if req.StartIndex != nil && *req.StartIndex > 0 {
		startIndex = *req.StartIndex
	}
	if req.Count != nil {
		count = *req.Count
		if count < 0 {
			count = 0
		}
		if count > 200 {
			count = 200
		}
	}
	return startIndex, count
}

func searchUnsupported(req SearchRequest) error {
	if len(req.Attributes) > 0 || len(req.ExcludedAttributes) > 0 {
		return statusError(http.StatusNotImplemented, "", "attributes and excludedAttributes selection is not supported")
	}
	return nil
}

func userResource(u *models.User) UserResource {
	name := &SCIMName{Formatted: u.Name, GivenName: u.FirstName, FamilyName: u.LastName}
	if name.Formatted == "" && name.GivenName == "" && name.FamilyName == "" {
		name = nil
	}
	display := u.Name
	if display == "" {
		display = strings.TrimSpace(u.FirstName + " " + u.LastName)
	}
	return UserResource{
		Schemas:     []string{SchemaUser},
		ID:          u.ID.String(),
		ExternalID:  u.SCIMExternalID,
		UserName:    u.Email,
		DisplayName: display,
		Name:        name,
		Emails:      []SCIMEmail{{Value: u.Email, Type: "work", Primary: true}},
		Active:      u.IsActive,
		Meta: SCIMMeta{
			ResourceType: "User",
			Created:      u.CreatedAt.UTC().Format(time.RFC3339),
			LastModified: u.UpdatedAt.UTC().Format(time.RFC3339),
			Location:     "/scim/v2/Users/" + u.ID.String(),
			Version:      scimVersion(u.UpdatedAt),
		},
	}
}

func groupResource(t *models.Team, members []GroupMemberInfo) GroupResource {
	resourceMembers := make([]SCIMMember, 0, len(members))
	for _, m := range members {
		resourceMembers = append(resourceMembers, SCIMMember{
			Value:   m.UserID.String(),
			Display: m.Email,
			Ref:     "/scim/v2/Users/" + m.UserID.String(),
			Type:    "User",
		})
	}
	return GroupResource{
		Schemas:     []string{SchemaGroup},
		ID:          t.ID.String(),
		ExternalID:  t.SCIMExternalID,
		DisplayName: t.Name,
		Members:     resourceMembers,
		Meta: SCIMMeta{
			ResourceType: "Group",
			Created:      t.CreatedAt.UTC().Format(time.RFC3339),
			LastModified: t.UpdatedAt.UTC().Format(time.RFC3339),
			Location:     "/scim/v2/Groups/" + t.ID.String(),
			Version:      scimVersion(t.UpdatedAt),
		},
	}
}

func respondSCIM(c *gin.Context, status int, payload interface{}) {
	c.Header("Content-Type", ContentType)
	c.JSON(status, payload)
}

func (h *Handler) respondSCIMError(c *gin.Context, err error) {
	if organizationID := scimOrganizationID(c); organizationID != "" && h != nil && h.Service != nil {
		if parsed, parseErr := uuid.Parse(organizationID); parseErr == nil {
			h.Service.RecordFailure(parsed, scimActor(c), c.Request.Method+" "+c.FullPath(), err)
		}
	}
	if apiErr, ok := err.(*APIError); ok {
		respondSCIM(c, apiErr.Status, errorResponse(apiErr.Status, apiErr.SCIMType, apiErr.Detail))
		return
	}
	respondSCIM(c, http.StatusInternalServerError, errorResponse(http.StatusInternalServerError, "", "Internal server error"))
}

func badRequest(scimType, detail string) error {
	return statusError(http.StatusBadRequest, scimType, detail)
}

func parsePage(c *gin.Context) (startIndex, count int) {
	startIndex = 1
	count = 100
	if raw := c.Query("startIndex"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			startIndex = n
		}
	}
	if raw := c.Query("count"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			count = n
			if count > 200 {
				count = 200
			}
		}
	}
	return startIndex, count
}

func userNameFromRequest(req userRequest) string {
	if strings.TrimSpace(req.UserName) != "" {
		return req.UserName
	}
	for _, email := range req.Emails {
		if email.Primary && email.Value != "" {
			return email.Value
		}
	}
	for _, email := range req.Emails {
		if email.Value != "" {
			return email.Value
		}
	}
	return ""
}

func userInputFromRequest(req userRequest) UserInput {
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	first, last := "", ""
	if req.Name != nil {
		first, last = req.Name.GivenName, req.Name.FamilyName
	}
	return UserInput{
		Email:       userNameFromRequest(req),
		UserName:    req.UserName,
		DisplayName: req.DisplayName,
		FirstName:   first,
		LastName:    last,
		ExternalID:  req.ExternalID,
		Active:      active,
	}
}

func userRequestFromModel(u *models.User) userRequest {
	active := u.IsActive
	return userRequest{
		UserName:    u.Email,
		ExternalID:  u.SCIMExternalID,
		DisplayName: displayName("", u.FirstName, u.LastName),
		Active:      &active,
		Emails:      []SCIMEmail{{Value: u.Email, Type: "work", Primary: true}},
	}
}

func userStateFromModel(u *models.User) (userRequest, string, string, string) {
	active := u.IsActive
	req := userRequest{
		UserName:    u.Email,
		ExternalID:  u.SCIMExternalID,
		DisplayName: displayName("", u.FirstName, u.LastName),
		Active:      &active,
		Emails:      []SCIMEmail{{Value: u.Email, Type: "work", Primary: true}},
	}
	display := displayName(u.Name, u.FirstName, u.LastName)
	return req, display, u.FirstName, u.LastName
}

// ─── Discovery ──────────────────────────────────────────────────────────────────

func (h *Handler) ServiceProviderConfig(c *gin.Context) {
	respondSCIM(c, http.StatusOK, gin.H{
		"schemas":        []string{SchemaServiceProviderConfig},
		"patch":          gin.H{"supported": true},
		"bulk":           gin.H{"supported": false, "maxOperations": 0, "maxPayloadSize": 0},
		"filter":         gin.H{"supported": true, "maxResults": 200},
		"changePassword": gin.H{"supported": false},
		"sort":           gin.H{"supported": true},
		"etag":           gin.H{"supported": true},
		"authenticationSchemes": []gin.H{{
			"type": "oauthbearer", "name": "OAuth Bearer Token",
			"description": "Organisation-scoped SCIM bearer token", "primary": true,
		}},
		"meta": gin.H{"resourceType": "ServiceProviderConfig", "location": "/scim/v2/ServiceProviderConfig"},
	})
}

func (h *Handler) ResourceTypes(c *gin.Context) {
	respondSCIM(c, http.StatusOK, ListResponse{
		Schemas:      []string{SchemaListResponse},
		TotalResults: 2,
		StartIndex:   1,
		ItemsPerPage: 2,
		Resources: []gin.H{
			{"schemas": []string{SchemaResourceType}, "id": "User", "name": "User", "endpoint": "/Users", "schema": SchemaUser, "meta": gin.H{"resourceType": "ResourceType", "location": "/scim/v2/ResourceTypes/User"}},
			{"schemas": []string{SchemaResourceType}, "id": "Group", "name": "Group", "endpoint": "/Groups", "schema": SchemaGroup, "meta": gin.H{"resourceType": "ResourceType", "location": "/scim/v2/ResourceTypes/Group"}},
		},
	})
}

func (h *Handler) Schemas(c *gin.Context) {
	attr := func(name, typ string, multi bool, required bool, mutability string) gin.H {
		return gin.H{"name": name, "type": typ, "multiValued": multi, "required": required, "mutability": mutability, "returned": "default", "uniqueness": "none"}
	}
	userSchema := gin.H{
		"schemas": []string{SchemaSchema}, "id": SchemaUser, "name": "User",
		"description": "User Account", "attributes": []gin.H{
			attr("userName", "string", false, true, "readWrite"),
			attr("name", "complex", false, false, "readWrite"),
			attr("displayName", "string", false, false, "readWrite"),
			attr("emails", "complex", true, false, "readWrite"),
			attr("active", "boolean", false, false, "readWrite"),
			attr("externalId", "string", false, false, "readWrite"),
		},
		"meta": gin.H{"resourceType": "Schema", "location": "/scim/v2/Schemas/" + SchemaUser},
	}
	groupSchema := gin.H{
		"schemas": []string{SchemaSchema}, "id": SchemaGroup, "name": "Group",
		"description": "Group", "attributes": []gin.H{
			attr("displayName", "string", false, true, "readWrite"),
			attr("members", "complex", true, false, "readWrite"),
			attr("externalId", "string", false, false, "readWrite"),
		},
		"meta": gin.H{"resourceType": "Schema", "location": "/scim/v2/Schemas/" + SchemaGroup},
	}
	respondSCIM(c, http.StatusOK, ListResponse{
		Schemas:      []string{SchemaListResponse},
		TotalResults: 2,
		StartIndex:   1,
		ItemsPerPage: 2,
		Resources:    []gin.H{userSchema, groupSchema},
	})
}

// ─── Users ──────────────────────────────────────────────────────────────────────

func (h *Handler) ListUsers(c *gin.Context) {
	orgID := scimOrganizationID(c)
	query, parseErr := parseUserFilter(c.Query("filter"))
	if parseErr != nil {
		h.respondSCIMError(c, parseErr)
		return
	}
	start, count := parsePage(c)
	users, total, err := h.Service.ListUsers(orgID, query, start, count, c.Query("sortBy"), c.Query("sortOrder"))
	if err != nil {
		h.respondSCIMError(c, statusError(500, "", "Failed to list users"))
		return
	}
	resources := make([]UserResource, 0, len(users))
	if count > 0 {
		for i := range users {
			resources = append(resources, userResource(&users[i]))
		}
	}
	respondSCIM(c, http.StatusOK, ListResponse{
		Schemas: []string{SchemaListResponse}, TotalResults: total, StartIndex: start, ItemsPerPage: len(resources), Resources: resources,
	})
}

// SearchUsers implements POST /Users/.search (RFC 7644 section 3.4.2.1).
func (h *Handler) SearchUsers(c *gin.Context) {
	var req SearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM SearchRequest payload"))
		return
	}
	if unsupported := searchUnsupported(req); unsupported != nil {
		h.respondSCIMError(c, unsupported)
		return
	}
	query, parseErr := parseUserFilter(req.Filter)
	if parseErr != nil {
		h.respondSCIMError(c, parseErr)
		return
	}
	start, count := searchPage(req)
	users, total, err := h.Service.ListUsers(scimOrganizationID(c), query, start, count, req.SortBy, req.SortOrder)
	if err != nil {
		h.respondSCIMError(c, statusError(500, "", "Failed to search users"))
		return
	}
	resources := make([]UserResource, 0, len(users))
	if count > 0 {
		for i := range users {
			resources = append(resources, userResource(&users[i]))
		}
	}
	respondSCIM(c, http.StatusOK, ListResponse{
		Schemas: []string{SchemaListResponse}, TotalResults: total, StartIndex: start, ItemsPerPage: len(resources), Resources: resources,
	})
}

func (h *Handler) CreateUser(c *gin.Context) {
	var req userRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM User payload"))
		return
	}
	user, err := h.Service.CreateUser(scimOrganizationID(c), userInputFromRequest(req), scimActor(c))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	c.Header("Location", "/scim/v2/Users/"+user.ID.String())
	c.Header("ETag", scimVersion(user.UpdatedAt))
	respondSCIM(c, http.StatusCreated, userResource(user))
}

func (h *Handler) GetUser(c *gin.Context) {
	user, err := h.Service.GetUser(scimOrganizationID(c), c.Param("id"))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	c.Header("ETag", scimVersion(user.UpdatedAt))
	respondSCIM(c, http.StatusOK, userResource(user))
}

func (h *Handler) ReplaceUser(c *gin.Context) {
	var req userRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM User payload"))
		return
	}
	current, getErr := h.Service.GetUser(scimOrganizationID(c), c.Param("id"))
	if getErr != nil {
		h.respondSCIMError(c, getErr)
		return
	}
	if err := checkIfMatch(c, current.UpdatedAt); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	in := userInputFromRequest(req)
	user, err := h.Service.UpdateUser(scimOrganizationID(c), c.Param("id"), UserUpdate{
		Email: in.Email, DisplayName: in.DisplayName, FirstName: in.FirstName,
		LastName: in.LastName, ExternalID: in.ExternalID, Active: in.Active,
	}, scimActor(c))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	c.Header("ETag", scimVersion(user.UpdatedAt))
	respondSCIM(c, http.StatusOK, userResource(user))
}

func (h *Handler) PatchUser(c *gin.Context) {
	var patch PatchRequest
	if err := c.ShouldBindJSON(&patch); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM PatchOp payload"))
		return
	}
	user, err := h.Service.GetUser(scimOrganizationID(c), c.Param("id"))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	if err := checkIfMatch(c, user.UpdatedAt); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	state, display, first, last := userStateFromModel(user)
	state.DisplayName = display
	state.Name = &SCIMName{GivenName: first, FamilyName: last}
	for _, op := range patch.Operations {
		if applyErr := applyUserPatchOperation(&state, op); applyErr != nil {
			h.respondSCIMError(c, applyErr)
			return
		}
	}
	active := true
	if state.Active != nil {
		active = *state.Active
	}
	email := userNameFromRequest(state)
	updated, err := h.Service.UpdateUser(scimOrganizationID(c), c.Param("id"), UserUpdate{
		Email: email, DisplayName: state.DisplayName, FirstName: state.Name.GivenName,
		LastName: state.Name.FamilyName, ExternalID: state.ExternalID, Active: active,
	}, scimActor(c))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	c.Header("ETag", scimVersion(updated.UpdatedAt))
	respondSCIM(c, http.StatusOK, userResource(updated))
}

func (h *Handler) DeleteUser(c *gin.Context) {
	current, err := h.Service.GetUser(scimOrganizationID(c), c.Param("id"))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	if err := checkIfMatch(c, current.UpdatedAt); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	if err := h.Service.DeleteUser(scimOrganizationID(c), c.Param("id"), scimActor(c)); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func applyUserPatchOperation(state *userRequest, op PatchOperation) error {
	operation := strings.ToLower(strings.TrimSpace(op.Op))
	if operation != "add" && operation != "replace" && operation != "remove" {
		return badRequest("invalidSyntax", "Unsupported PATCH op")
	}
	path := strings.ToLower(strings.TrimSpace(op.Path))
	if path == "" {
		if operation == "remove" {
			return badRequest("invalidPath", "remove requires a path")
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(op.Value, &fields); err != nil {
			return badRequest("invalidValue", "PATCH value must be an object when path is empty")
		}
		for field, raw := range fields {
			rawOp := PatchOperation{Op: operation, Path: field, Value: raw}
			if err := applyUserPatchOperation(state, rawOp); err != nil {
				return err
			}
		}
		return nil
	}
	switch {
	case path == "active":
		if operation == "remove" {
			falseValue := false
			state.Active = &falseValue
			return nil
		}
		var value bool
		if err := json.Unmarshal(op.Value, &value); err != nil {
			return badRequest("invalidValue", "active must be a boolean")
		}
		state.Active = &value
	case path == "externalid":
		if operation == "remove" {
			state.ExternalID = ""
			return nil
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.ExternalID = value
	case path == "displayname":
		if operation == "remove" {
			state.DisplayName = ""
			return nil
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.DisplayName = value
	case path == "username":
		if operation == "remove" {
			return badRequest("invalidPath", "userName cannot be removed")
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.UserName = value
	case path == "name":
		if operation == "remove" {
			state.Name = &SCIMName{}
			return nil
		}
		var name SCIMName
		if err := json.Unmarshal(op.Value, &name); err != nil {
			return badRequest("invalidValue", "name must be an object")
		}
		state.Name = &name
	case path == "name.givenname":
		if state.Name == nil {
			state.Name = &SCIMName{}
		}
		if operation == "remove" {
			state.Name.GivenName = ""
			return nil
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.Name.GivenName = value
	case path == "name.familyname":
		if state.Name == nil {
			state.Name = &SCIMName{}
		}
		if operation == "remove" {
			state.Name.FamilyName = ""
			return nil
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.Name.FamilyName = value
	case path == "name.formatted":
		if state.Name == nil {
			state.Name = &SCIMName{}
		}
		if operation == "remove" {
			state.Name.Formatted = ""
			return nil
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.Name.Formatted = value
		state.DisplayName = value
	case strings.HasPrefix(path, "emails"):
		if operation == "remove" {
			return badRequest("invalidPath", "emails cannot be removed")
		}
		if path == "emails" {
			var emails []SCIMEmail
			if err := json.Unmarshal(op.Value, &emails); err != nil {
				return badRequest("invalidValue", "emails must be an array")
			}
			if len(emails) > 0 {
				state.Emails = emails
				state.UserName = emails[0].Value
			}
			return nil
		}
		value, err := patchString(op.Value)
		if err != nil {
			return err
		}
		state.UserName = value
		state.Emails = []SCIMEmail{{Value: value, Type: "work", Primary: true}}
	default:
		return badRequest("invalidPath", fmt.Sprintf("Unsupported PATCH path %q", op.Path))
	}
	return nil
}

func patchString(raw json.RawMessage) (string, error) {
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", badRequest("invalidValue", "PATCH value must be a string")
	}
	return value, nil
}

// ─── Groups ─────────────────────────────────────────────────────────────────────

func (h *Handler) ListGroups(c *gin.Context) {
	orgID := scimOrganizationID(c)
	query, parseErr := parseGroupFilter(c.Query("filter"))
	if parseErr != nil {
		h.respondSCIMError(c, parseErr)
		return
	}
	start, count := parsePage(c)
	teams, total, err := h.Service.ListTeams(orgID, query, start, count, c.Query("sortBy"), c.Query("sortOrder"))
	if err != nil {
		h.respondSCIMError(c, statusError(500, "", "Failed to list groups"))
		return
	}
	resources := make([]GroupResource, 0, len(teams))
	if count > 0 {
		for i := range teams {
			team := &teams[i]
			members, _ := h.Service.TeamMembers(team.ID.String())
			resources = append(resources, groupResource(team, members))
		}
	}
	respondSCIM(c, http.StatusOK, ListResponse{
		Schemas: []string{SchemaListResponse}, TotalResults: total, StartIndex: start, ItemsPerPage: len(resources), Resources: resources,
	})
}

// SearchGroups implements POST /Groups/.search (RFC 7644 section 3.4.2.1).
func (h *Handler) SearchGroups(c *gin.Context) {
	var req SearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM SearchRequest payload"))
		return
	}
	if unsupported := searchUnsupported(req); unsupported != nil {
		h.respondSCIMError(c, unsupported)
		return
	}
	query, parseErr := parseGroupFilter(req.Filter)
	if parseErr != nil {
		h.respondSCIMError(c, parseErr)
		return
	}
	start, count := searchPage(req)
	teams, total, err := h.Service.ListTeams(scimOrganizationID(c), query, start, count, req.SortBy, req.SortOrder)
	if err != nil {
		h.respondSCIMError(c, statusError(500, "", "Failed to search groups"))
		return
	}
	resources := make([]GroupResource, 0, len(teams))
	if count > 0 {
		for i := range teams {
			team := &teams[i]
			members, _ := h.Service.TeamMembers(team.ID.String())
			resources = append(resources, groupResource(team, members))
		}
	}
	respondSCIM(c, http.StatusOK, ListResponse{
		Schemas: []string{SchemaListResponse}, TotalResults: total, StartIndex: start, ItemsPerPage: len(resources), Resources: resources,
	})
}

// Bulk implements the RFC 7644 bulk endpoint as an explicitly unsupported operation.
func (h *Handler) Bulk(c *gin.Context) {
	h.respondSCIMError(c, statusError(http.StatusNotImplemented, "", "SCIM bulk operations are not supported"))
}

func groupMemberValues(req groupRequest) []string {
	ids := make([]string, 0, len(req.Members))
	for _, member := range req.Members {
		ids = append(ids, member.Value)
	}
	return ids
}

func (h *Handler) CreateGroup(c *gin.Context) {
	var req groupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM Group payload"))
		return
	}
	team, err := h.Service.CreateTeam(scimOrganizationID(c), req.DisplayName, req.ExternalID, groupMemberValues(req), scimActor(c))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	members, _ := h.Service.TeamMembers(team.ID.String())
	c.Header("Location", "/scim/v2/Groups/"+team.ID.String())
	c.Header("ETag", scimVersion(team.UpdatedAt))
	respondSCIM(c, http.StatusCreated, groupResource(team, members))
}

func (h *Handler) GetGroup(c *gin.Context) {
	team, err := h.Service.GetTeam(scimOrganizationID(c), c.Param("id"))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	members, _ := h.Service.TeamMembers(team.ID.String())
	c.Header("ETag", scimVersion(team.UpdatedAt))
	respondSCIM(c, http.StatusOK, groupResource(team, members))
}

func (h *Handler) ReplaceGroup(c *gin.Context) {
	var req groupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM Group payload"))
		return
	}
	current, getErr := h.Service.GetTeam(scimOrganizationID(c), c.Param("id"))
	if getErr != nil {
		h.respondSCIMError(c, getErr)
		return
	}
	if err := checkIfMatch(c, current.UpdatedAt); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	team, err := h.Service.UpdateTeam(scimOrganizationID(c), c.Param("id"), req.DisplayName, req.ExternalID, groupMemberValues(req), scimActor(c))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	members, _ := h.Service.TeamMembers(team.ID.String())
	c.Header("ETag", scimVersion(team.UpdatedAt))
	respondSCIM(c, http.StatusOK, groupResource(team, members))
}

func (h *Handler) PatchGroup(c *gin.Context) {
	var patch PatchRequest
	if err := c.ShouldBindJSON(&patch); err != nil {
		h.respondSCIMError(c, badRequest("invalidSyntax", "Invalid SCIM PatchOp payload"))
		return
	}
	team, err := h.Service.GetTeam(scimOrganizationID(c), c.Param("id"))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	if err := checkIfMatch(c, team.UpdatedAt); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	members, _ := h.Service.TeamMembers(team.ID.String())
	memberIDs := make([]string, 0, len(members))
	for _, member := range members {
		memberIDs = append(memberIDs, member.UserID.String())
	}
	displayName := team.Name
	externalID := team.SCIMExternalID
	for _, op := range patch.Operations {
		opName := strings.ToLower(strings.TrimSpace(op.Op))
		if opName != "add" && opName != "replace" && opName != "remove" {
			h.respondSCIMError(c, badRequest("invalidSyntax", "Unsupported PATCH op"))
			return
		}
		path := strings.ToLower(strings.TrimSpace(op.Path))
		switch {
		case path == "displayname":
			if opName == "remove" {
				h.respondSCIMError(c, badRequest("invalidPath", "displayName cannot be removed"))
				return
			}
			value, valueErr := patchString(op.Value)
			if valueErr != nil {
				h.respondSCIMError(c, valueErr)
				return
			}
			displayName = value
		case path == "externalid":
			if opName == "remove" {
				externalID = ""
			} else {
				value, valueErr := patchString(op.Value)
				if valueErr != nil {
					h.respondSCIMError(c, valueErr)
					return
				}
				externalID = value
			}
		case path == "members" || strings.HasPrefix(path, "members["):
			var values []string
			if strings.HasPrefix(path, "members[") {
				if opName != "remove" {
					h.respondSCIMError(c, badRequest("invalidPath", "members[value eq ...] supports remove only"))
					return
				}
				start := strings.Index(path, "\"")
				end := strings.LastIndex(path, "\"")
				if start < 0 || end <= start {
					h.respondSCIMError(c, badRequest("invalidPath", "Invalid members path"))
					return
				}
				values = []string{path[start+1 : end]}
			} else if opName != "remove" || len(op.Value) > 0 {
				var memberRefs []SCIMMember
				if err := json.Unmarshal(op.Value, &memberRefs); err != nil {
					h.respondSCIMError(c, badRequest("invalidValue", "members must be an array"))
					return
				}
				for _, member := range memberRefs {
					values = append(values, member.Value)
				}
			}
			memberIDs = applyGroupMemberPatch(memberIDs, values, opName, path == "members")
		case path == "":
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(op.Value, &fields); err != nil {
				h.respondSCIMError(c, badRequest("invalidValue", "PATCH value must be an object when path is empty"))
				return
			}
			for field, raw := range fields {
				switch strings.ToLower(field) {
				case "displayname":
					value, valueErr := patchString(raw)
					if valueErr != nil {
						h.respondSCIMError(c, valueErr)
						return
					}
					displayName = value
				case "externalid":
					if opName == "remove" {
						externalID = ""
					} else {
						value, valueErr := patchString(raw)
						if valueErr != nil {
							h.respondSCIMError(c, valueErr)
							return
						}
						externalID = value
					}
				case "members":
					var memberRefs []SCIMMember
					if err := json.Unmarshal(raw, &memberRefs); err != nil {
						h.respondSCIMError(c, badRequest("invalidValue", "members must be an array"))
						return
					}
					values := make([]string, 0, len(memberRefs))
					for _, member := range memberRefs {
						values = append(values, member.Value)
					}
					memberIDs = applyGroupMemberPatch(memberIDs, values, opName, true)
				default:
					h.respondSCIMError(c, badRequest("invalidPath", fmt.Sprintf("Unsupported PATCH path %q", field)))
					return
				}
			}
		default:
			h.respondSCIMError(c, badRequest("invalidPath", fmt.Sprintf("Unsupported PATCH path %q", op.Path)))
			return
		}
	}
	updated, err := h.Service.UpdateTeam(scimOrganizationID(c), c.Param("id"), displayName, externalID, memberIDs, scimActor(c))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	finalMembers, _ := h.Service.TeamMembers(updated.ID.String())
	c.Header("ETag", scimVersion(updated.UpdatedAt))
	respondSCIM(c, http.StatusOK, groupResource(updated, finalMembers))
}

func applyGroupMemberPatch(current, values []string, op string, barePath bool) []string {
	normalize := func(ids []string) []string {
		seen := make(map[string]bool, len(ids))
		result := make([]string, 0, len(ids))
		for _, id := range ids {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			result = append(result, id)
		}
		return result
	}
	remove := make(map[string]bool, len(values))
	for _, value := range values {
		remove[strings.TrimSpace(value)] = true
	}
	switch op {
	case "replace":
		if barePath {
			return normalize(values)
		}
		return current
	case "remove":
		if len(values) == 0 {
			return []string{}
		}
		result := make([]string, 0, len(current))
		for _, id := range current {
			if !remove[id] {
				result = append(result, id)
			}
		}
		return result
	default: // add
		return normalize(append(append([]string{}, current...), values...))
	}
}

func (h *Handler) DeleteGroup(c *gin.Context) {
	current, err := h.Service.GetTeam(scimOrganizationID(c), c.Param("id"))
	if err != nil {
		h.respondSCIMError(c, err)
		return
	}
	if err := checkIfMatch(c, current.UpdatedAt); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	if err := h.Service.DeleteTeam(scimOrganizationID(c), c.Param("id"), scimActor(c)); err != nil {
		h.respondSCIMError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
