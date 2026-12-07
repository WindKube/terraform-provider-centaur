package client

import (
	"context"
	"net/http"
)

const roles = "roles"

// RoleInput is sent whole: a nil Name clears the name and nil Labels clear the labels.
type RoleInput struct {
	ForeignID string  `json:"foreign_id"`
	Name      *string `json:"name"`
	Labels    Labels  `json:"labels"`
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

// PutRole writes the role addressed by id. An OID only updates; a foreign_id
// upserts, so resources look it up before creating.
func (c *Client) PutRole(ctx context.Context, id string, in RoleInput) (*Role, error) {
	if in.Labels == nil {
		in.Labels = Labels{}
	}
	return write[Role](ctx, c, http.MethodPut, itemPath(roles, id), in)
}

func (c *Client) DeleteRole(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, itemPath(roles, id), nil, nil)
}

func (c *Client) ListRoles(ctx context.Context) ([]Role, error) {
	return list[Role](ctx, c, collectionPath(roles))
}
