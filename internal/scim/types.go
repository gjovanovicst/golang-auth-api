package scim

import (
	"encoding/json"
	"fmt"
)

const (
	ContentType = "application/scim+json; charset=utf-8"

	SchemaUser                  = "urn:ietf:params:scim:schemas:core:2.0:User"
	SchemaGroup                 = "urn:ietf:params:scim:schemas:core:2.0:Group"
	SchemaListResponse          = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	SchemaError                 = "urn:ietf:params:scim:api:messages:2.0:Error"
	SchemaPatchOp               = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	SchemaServiceProviderConfig = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	SchemaResourceType          = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	SchemaSchema                = "urn:ietf:params:scim:schemas:core:2.0:Schema"
)

// APIError is a SCIM-shaped error returned by the service and mapped by the handler.
type APIError struct {
	Status   int
	SCIMType string
	Detail   string
}

func (e *APIError) Error() string {
	return e.Detail
}

func newAPIError(status int, scimType, detail string) *APIError {
	return &APIError{Status: status, SCIMType: scimType, Detail: detail}
}

// SCIMName is the RFC 7643 name complex attribute.
type SCIMName struct {
	Formatted  string `json:"formatted,omitempty"`
	GivenName  string `json:"givenName,omitempty"`
	FamilyName string `json:"familyName,omitempty"`
}

// SCIMEmail is one entry of the RFC 7643 emails multi-valued attribute.
type SCIMEmail struct {
	Value   string `json:"value"`
	Type    string `json:"type,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

// SCIMMeta is the RFC 7643 resource metadata.
type SCIMMeta struct {
	ResourceType string `json:"resourceType"`
	Created      string `json:"created,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Location     string `json:"location,omitempty"`
	Version      string `json:"version,omitempty"`
}

// UserResource is the RFC 7643 core User representation used by this server.
type UserResource struct {
	Schemas     []string    `json:"schemas"`
	ID          string      `json:"id"`
	ExternalID  string      `json:"externalId,omitempty"`
	UserName    string      `json:"userName"`
	DisplayName string      `json:"displayName,omitempty"`
	Name        *SCIMName   `json:"name,omitempty"`
	Emails      []SCIMEmail `json:"emails,omitempty"`
	Active      bool        `json:"active"`
	Meta        SCIMMeta    `json:"meta"`
}

// SCIMMember is one group member reference.
type SCIMMember struct {
	Value   string `json:"value"`
	Display string `json:"display,omitempty"`
	Ref     string `json:"$ref,omitempty"`
	Type    string `json:"type,omitempty"`
}

// GroupResource is the RFC 7643 core Group representation used by this server.
type GroupResource struct {
	Schemas     []string     `json:"schemas"`
	ID          string       `json:"id"`
	ExternalID  string       `json:"externalId,omitempty"`
	DisplayName string       `json:"displayName"`
	Members     []SCIMMember `json:"members,omitempty"`
	Meta        SCIMMeta     `json:"meta"`
}

// ListResponse is the RFC 7644 list envelope.
type ListResponse struct {
	Schemas      []string    `json:"schemas"`
	TotalResults int         `json:"totalResults"`
	StartIndex   int         `json:"startIndex"`
	ItemsPerPage int         `json:"itemsPerPage"`
	Resources    interface{} `json:"Resources"`
}

// ErrorResponse is the RFC 7644 error envelope.
type ErrorResponse struct {
	Schemas  []string `json:"schemas"`
	Status   string   `json:"status"`
	SCIMType string   `json:"scimType,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

// PatchOperation is one RFC 7644 PATCH operation.
type PatchOperation struct {
	Op    string          `json:"op"`
	Path  string          `json:"path,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// PatchRequest is the RFC 7644 PATCH request envelope.
type PatchRequest struct {
	Schemas    []string         `json:"schemas"`
	Operations []PatchOperation `json:"operations"`
}

// UserInput holds the fields used to create or replace an organisation identity.
type UserInput struct {
	Email       string
	UserName    string
	DisplayName string
	FirstName   string
	LastName    string
	ExternalID  string
	Active      bool
}

// UserUpdate holds a partial/full update of an organisation identity.
type UserUpdate struct {
	Email       string
	DisplayName string
	FirstName   string
	LastName    string
	ExternalID  string
	Active      bool
}

// UserQuery is the supported user filter parsed from ?filter=.
type UserQuery struct {
	ID           string
	IDOp         string
	Email        string
	EmailOp      string
	Active       *bool
	ExternalID   string
	ExternalIDOp string
	Name         string
	NameOp       string
	FirstName    string
	FirstNameOp  string
	LastName     string
	LastNameOp   string
}

// GroupQuery is the supported group filter parsed from ?filter=.
type GroupQuery struct {
	ID            string
	IDOp          string
	DisplayName   string
	DisplayNameOp string
	ExternalID    string
	ExternalIDOp  string
}

// SearchRequest is the RFC 7644 .search request envelope. StartIndex and Count are
// pointers so omitted values use the API defaults while an explicit count=0 still returns
// only totalResults.
type SearchRequest struct {
	Schemas            []string `json:"schemas,omitempty"`
	Filter             string   `json:"filter,omitempty"`
	SortBy             string   `json:"sortBy,omitempty"`
	SortOrder          string   `json:"sortOrder,omitempty"`
	StartIndex         *int     `json:"startIndex,omitempty"`
	Count              *int     `json:"count,omitempty"`
	Attributes         []string `json:"attributes,omitempty"`
	ExcludedAttributes []string `json:"excludedAttributes,omitempty"`
}

func errorResponse(status int, scimType, detail string) ErrorResponse {
	return ErrorResponse{
		Schemas:  []string{SchemaError},
		Status:   fmt.Sprintf("%d", status),
		SCIMType: scimType,
		Detail:   detail,
	}
}

func statusError(status int, scimType, detail string) *APIError {
	return &APIError{Status: status, SCIMType: scimType, Detail: detail}
}
