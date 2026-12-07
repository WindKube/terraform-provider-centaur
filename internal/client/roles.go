package client

import (
	"context"
	"net/http"
)

const roles = "roles"

// RoleInput omits nil fields, which the Console keeps as stored.
type RoleInput struct {
	ForeignID string  `json:"foreign_id"`
	Name      *string `json:"name,omitempty"`
	Labels    *Labels `json:"labels,omitempty"`
}

type Role struct {
	ID        string  `json:"id"`
	ForeignID *string `json:"foreign_id"`
	Name      *string `json:"name"`
	Labels    Labels  `json:"labels"`
}

// GetRole fetches a role by OID (role_...).
func (c *Client) GetRole(ctx context.Context, id string) (*Role, error) {
	return get[Role](ctx, c, itemPath(roles, id))
}

func (c *Client) LookupRole(ctx context.Context, foreignID string) (*Role, error) {
	return get[Role](ctx, c, lookupPath(roles, foreignID))
}

// UpsertRole creates or updates the role keyed by in.ForeignID.
func (c *Client) UpsertRole(ctx context.Context, in RoleInput) (*Role, error) {
	return write[Role](ctx, c, http.MethodPut, itemPath(roles, in.ForeignID), in)
}

func (c *Client) DeleteRole(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, itemPath(roles, id), nil, nil)
}

func (c *Client) ListRoles(ctx context.Context) ([]Role, error) {
	return list[Role](ctx, c, collectionPath(roles))
}
