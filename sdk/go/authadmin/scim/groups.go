package scim

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

// ListGroups returns SCIM groups filtered and paginated through query parameters.
func (c *Client) ListGroups(ctx context.Context, opts ListOptions) (*ListResponse[Group], error) {
	var response ListResponse[Group]
	if err := c.request(ctx, http.MethodGet, "/scim/v2/Groups", opts.values(), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// SearchGroups implements the RFC 7644 POST /Groups/.search operation.
func (c *Client) SearchGroups(ctx context.Context, req SearchRequest) (*ListResponse[Group], error) {
	var response ListResponse[Group]
	if err := c.request(ctx, http.MethodPost, "/scim/v2/Groups/.search", nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetGroup retrieves one SCIM group.
func (c *Client) GetGroup(ctx context.Context, id string) (*Group, error) {
	var response Group
	path := "/scim/v2/Groups/" + url.PathEscape(id)
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateGroup provisions a SCIM group (team) in the token's organisation.
func (c *Client) CreateGroup(ctx context.Context, input GroupInput) (*Group, error) {
	input.Schemas = withSchema(input.Schemas, SchemaGroup)
	var response Group
	if err := c.request(ctx, http.MethodPost, "/scim/v2/Groups", nil, input, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ReplaceGroup replaces a SCIM group. WithIfMatch supplies an optional ETag precondition.
func (c *Client) ReplaceGroup(
	ctx context.Context,
	id string,
	input GroupInput,
	options ...MutationOption,
) (*Group, error) {
	input.Schemas = withSchema(input.Schemas, SchemaGroup)
	var response Group
	path := fmt.Sprintf("/scim/v2/Groups/%s", url.PathEscape(id))
	if err := c.request(ctx, http.MethodPut, path, nil, input, &response, options...); err != nil {
		return nil, err
	}
	return &response, nil
}

// PatchGroup applies SCIM PatchOp operations to a group.
func (c *Client) PatchGroup(
	ctx context.Context,
	id string,
	operations []PatchOperation,
	options ...MutationOption,
) (*Group, error) {
	var response Group
	path := fmt.Sprintf("/scim/v2/Groups/%s", url.PathEscape(id))
	body := patchRequest{Schemas: []string{SchemaPatch}, Operations: operations}
	if err := c.request(ctx, http.MethodPatch, path, nil, body, &response, options...); err != nil {
		return nil, err
	}
	return &response, nil
}

// DeleteGroup deletes a SCIM group.
func (c *Client) DeleteGroup(ctx context.Context, id string, options ...MutationOption) error {
	path := fmt.Sprintf("/scim/v2/Groups/%s", url.PathEscape(id))
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil, options...)
}
