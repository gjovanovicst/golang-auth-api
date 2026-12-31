package scim

import (
	"context"
	"net/http"
)

// ServiceProviderConfig returns the SCIM service provider configuration.
func (c *Client) ServiceProviderConfig(ctx context.Context) (*ServiceProviderConfig, error) {
	var response ServiceProviderConfig
	if err := c.request(ctx, http.MethodGet, "/scim/v2/ServiceProviderConfig", nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// ResourceTypes returns the SCIM resource types.
func (c *Client) ResourceTypes(ctx context.Context) (*ListResponse[ResourceType], error) {
	var response ListResponse[ResourceType]
	if err := c.request(ctx, http.MethodGet, "/scim/v2/ResourceTypes", nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}

// Schemas returns the SCIM schemas.
func (c *Client) Schemas(ctx context.Context) (*ListResponse[Schema], error) {
	var response ListResponse[Schema]
	if err := c.request(ctx, http.MethodGet, "/scim/v2/Schemas", nil, nil, &response); err != nil {
		return nil, err
	}
	return &response, nil
}
