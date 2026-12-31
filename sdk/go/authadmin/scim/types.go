package scim

import (
	"fmt"
	"net/url"
	"strings"
)

// Name is the SCIM core User name complex attribute.
type Name struct {
	Formatted  string `json:"formatted,omitempty"`
	GivenName  string `json:"givenName,omitempty"`
	FamilyName string `json:"familyName,omitempty"`
}

// Email is one SCIM core User email value.
type Email struct {
	Value   string `json:"value"`
	Type    string `json:"type,omitempty"`
	Primary bool   `json:"primary,omitempty"`
}

// Meta is the SCIM resource metadata.
type Meta struct {
	ResourceType string `json:"resourceType"`
	Created      string `json:"created,omitempty"`
	LastModified string `json:"lastModified,omitempty"`
	Location     string `json:"location,omitempty"`
	Version      string `json:"version,omitempty"`
}

// User is a SCIM core User resource returned by the API.
type User struct {
	Schemas     []string `json:"schemas"`
	ID          string   `json:"id"`
	ExternalID  string   `json:"externalId,omitempty"`
	UserName    string   `json:"userName"`
	DisplayName string   `json:"displayName,omitempty"`
	Name        *Name    `json:"name,omitempty"`
	Emails      []Email  `json:"emails,omitempty"`
	Active      bool     `json:"active"`
	Meta        Meta     `json:"meta"`
}

// UserInput creates or replaces a SCIM core User. Active is optional; when nil the API
// applies its default (active) behavior.
type UserInput struct {
	Schemas     []string `json:"schemas,omitempty"`
	ExternalID  string   `json:"externalId,omitempty"`
	UserName    string   `json:"userName"`
	DisplayName string   `json:"displayName,omitempty"`
	Name        *Name    `json:"name,omitempty"`
	Emails      []Email  `json:"emails,omitempty"`
	Active      *bool    `json:"active,omitempty"`
}

// Member is one SCIM core Group member reference.
type Member struct {
	Value   string `json:"value"`
	Display string `json:"display,omitempty"`
	Ref     string `json:"$ref,omitempty"`
	Type    string `json:"type,omitempty"`
}

// Group is a SCIM core Group resource returned by the API.
type Group struct {
	Schemas     []string `json:"schemas"`
	ID          string   `json:"id"`
	ExternalID  string   `json:"externalId,omitempty"`
	DisplayName string   `json:"displayName"`
	Members     []Member `json:"members,omitempty"`
	Meta        Meta     `json:"meta"`
}

// GroupInput creates or replaces a SCIM core Group.
type GroupInput struct {
	Schemas     []string `json:"schemas,omitempty"`
	ExternalID  string   `json:"externalId,omitempty"`
	DisplayName string   `json:"displayName"`
	Members     []Member `json:"members,omitempty"`
}

// ListResponse is the RFC 7644 list envelope.
type ListResponse[T any] struct {
	Schemas      []string `json:"schemas"`
	TotalResults int      `json:"totalResults"`
	StartIndex   int      `json:"startIndex"`
	ItemsPerPage int      `json:"itemsPerPage"`
	Resources    []T      `json:"Resources"`
}

// ListOptions filters a SCIM list request through query parameters.
type ListOptions struct {
	Filter     string
	StartIndex int
	Count      int
	SortBy     string
	SortOrder  string
}

func (o ListOptions) values() url.Values {
	values := url.Values{}
	if strings.TrimSpace(o.Filter) != "" {
		values.Set("filter", strings.TrimSpace(o.Filter))
	}
	if o.StartIndex > 0 {
		values.Set("startIndex", fmt.Sprintf("%d", o.StartIndex))
	}
	if o.Count > 0 {
		values.Set("count", fmt.Sprintf("%d", o.Count))
	}
	if strings.TrimSpace(o.SortBy) != "" {
		values.Set("sortBy", strings.TrimSpace(o.SortBy))
	}
	if strings.TrimSpace(o.SortOrder) != "" {
		values.Set("sortOrder", strings.TrimSpace(o.SortOrder))
	}
	return values
}

// SearchRequest is the RFC 7644 POST /.search request envelope.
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

// PatchOperation is one RFC 7644 PATCH operation. Value is marshaled as JSON; it may be a
// string, boolean, object, or array depending on Path.
type PatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path,omitempty"`
	Value any    `json:"value,omitempty"`
}

type patchRequest struct {
	Schemas    []string         `json:"schemas"`
	Operations []PatchOperation `json:"operations"`
}

// Support is a simple SCIM discovery capability flag.
type Support struct {
	Supported bool `json:"supported"`
}

// BulkSupport is the ServiceProviderConfig bulk capability.
type BulkSupport struct {
	Supported      bool `json:"supported"`
	MaxOperations  int  `json:"maxOperations"`
	MaxPayloadSize int  `json:"maxPayloadSize"`
}

// FilterSupport is the ServiceProviderConfig filter capability.
type FilterSupport struct {
	Supported  bool `json:"supported"`
	MaxResults int  `json:"maxResults"`
}

// AuthenticationScheme is one ServiceProviderConfig authentication scheme.
type AuthenticationScheme struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Primary     bool   `json:"primary"`
}

// ServiceProviderConfig is the SCIM discovery document.
type ServiceProviderConfig struct {
	Schemas               []string               `json:"schemas"`
	Patch                 Support                `json:"patch"`
	Bulk                  BulkSupport            `json:"bulk"`
	Filter                FilterSupport          `json:"filter"`
	ChangePassword        Support                `json:"changePassword"`
	Sort                  Support                `json:"sort"`
	ETag                  Support                `json:"etag"`
	AuthenticationSchemes []AuthenticationScheme `json:"authenticationSchemes"`
	Meta                  Meta                   `json:"meta"`
}

// ResourceType is one SCIM discovery ResourceType.
type ResourceType struct {
	Schemas  []string `json:"schemas"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Endpoint string   `json:"endpoint"`
	Schema   string   `json:"schema"`
	Meta     Meta     `json:"meta"`
}

// SchemaAttribute is one attribute described by a SCIM Schema resource.
type SchemaAttribute struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	MultiValued bool   `json:"multiValued"`
	Required    bool   `json:"required"`
	Mutability  string `json:"mutability"`
	Returned    string `json:"returned"`
	Uniqueness  string `json:"uniqueness"`
}

// Schema is one SCIM Schema discovery resource.
type Schema struct {
	Schemas     []string          `json:"schemas"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Attributes  []SchemaAttribute `json:"attributes"`
	Meta        Meta              `json:"meta"`
}
