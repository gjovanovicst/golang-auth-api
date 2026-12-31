package scim

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
)

func withSchema(schemas []string, schema string) []string {
	for _, existing := range schemas {
		if existing == schema {
			return schemas
		}
	}
	return append(append([]string{}, schemas...), schema)
}

// ListUsers returns SCIM users filtered and paginated through query parameters.
func (c *Client) ListUsers(ctx context.Context, opts ListOptions) (*ListResponse[User], error) {
	var response ListResponse[User]
	if err := c.request(ctx, http.MethodGet, "/scim/v2/Users", opts.values(), nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// SearchUsers implements the RFC 7644 POST /Users/.search operation.
func (c *Client) SearchUsers(ctx context.Context, req SearchRequest) (*ListResponse[User], error) {
	var response ListResponse[User]
	if err := c.request(ctx, http.MethodPost, "/scim/v2/Users/.search", nil, req, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// GetUser retrieves one SCIM user.
func (c *Client) GetUser(ctx context.Context, id string) (*User, error) {
	var response User
	path := "/scim/v2/Users/" + url.PathEscape(id)
	if err := c.request(ctx, http.MethodGet, path, nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// CreateUser provisions a SCIM user in the token's organisation.
func (c *Client) CreateUser(ctx context.Context, input UserInput) (*User, error) {
	input.Schemas = withSchema(input.Schemas, SchemaUser)
	var response User
	if err := c.request(ctx, http.MethodPost, "/scim/v2/Users", nil, input, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ReplaceUser replaces a SCIM user. WithIfMatch supplies an optional ETag precondition.
func (c *Client) ReplaceUser(
	ctx context.Context,
	id string,
	input UserInput,
	options ...MutationOption,
) (*User, error) {
	input.Schemas = withSchema(input.Schemas, SchemaUser)
	var response User
	path := fmt.Sprintf("/scim/v2/Users/%s", url.PathEscape(id))
	if err := c.request(ctx, http.MethodPut, path, nil, input, &response, options...); err != nil {
		return nil, err
	}
	return &response, nil
}

// PatchUser applies SCIM PatchOp operations to a user.
func (c *Client) PatchUser(
	ctx context.Context,
	id string,
	operations []PatchOperation,
	options ...MutationOption,
) (*User, error) {
	var response User
	path := fmt.Sprintf("/scim/v2/Users/%s", url.PathEscape(id))
	body := patchRequest{Schemas: []string{SchemaPatch}, Operations: operations}
	if err := c.request(ctx, http.MethodPatch, path, nil, body, &response, options...); err != nil {
		return nil, err
	}
	return &response, nil
}

// DeleteUser deprovisions a SCIM user. The server keeps the user row for audit.
func (c *Client) DeleteUser(ctx context.Context, id string, options ...MutationOption) error {
	path := fmt.Sprintf("/scim/v2/Users/%s", url.PathEscape(id))
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil, options...)
}
