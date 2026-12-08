package client

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const principals = "principals"

type Principal struct {
	ID                           string  `json:"id"`
	ForeignID                    *string `json:"foreign_id"`
	Name                         *string `json:"name"`
	Labels                       Labels  `json:"labels"`
	SandboxRepoCache             string  `json:"sandbox_repo_cache"`
	SandboxObservabilityEnabled  bool    `json:"sandbox_observability_enabled"`
	SandboxSessionsReadEnabled   bool    `json:"sandbox_sessions_read_enabled"`
	SandboxWorkflowsReadEnabled  bool    `json:"sandbox_workflows_read_enabled"`
	SandboxWorkflowsWriteEnabled bool    `json:"sandbox_workflows_write_enabled"`
}

// SandboxAccess holds the principal's sandbox fields; nil fields are left unchanged.
type SandboxAccess struct {
	RepoCache             *string `json:"sandbox_repo_cache,omitempty"`
	ObservabilityEnabled  *bool   `json:"sandbox_observability_enabled,omitempty"`
	SessionsReadEnabled   *bool   `json:"sandbox_sessions_read_enabled,omitempty"`
	WorkflowsReadEnabled  *bool   `json:"sandbox_workflows_read_enabled,omitempty"`
	WorkflowsWriteEnabled *bool   `json:"sandbox_workflows_write_enabled,omitempty"`
}

// GetPrincipal fetches a principal by OID (prn_...).
func (c *Client) GetPrincipal(ctx context.Context, id string) (*Principal, error) {
	return get[Principal](ctx, c, itemPath(principals, id))
}

func (c *Client) LookupPrincipal(ctx context.Context, foreignID string) (*Principal, error) {
	return get[Principal](ctx, c, lookupPath(principals, foreignID))
}

// UpdatePrincipalSandboxAccess writes by OID only, so a missing principal is a
// 404 instead of being created as it would be for a foreign_id.
func (c *Client) UpdatePrincipalSandboxAccess(ctx context.Context, id string, in SandboxAccess) (*Principal, error) {
	if !strings.HasPrefix(id, "prn_") {
		return nil, fmt.Errorf("principal id %q is not an OID (prn_...)", id)
	}
	return write[Principal](ctx, c, http.MethodPut, itemPath(principals, id), in)
}

func (c *Client) ListPrincipalRoles(ctx context.Context, principalID string) ([]Role, error) {
	var out envelope[[]Role]
	if err := c.do(ctx, http.MethodGet, itemPath(principals, principalID)+"/roles", nil, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// AssignRole is idempotent: assigning a held role succeeds and changes nothing.
func (c *Client) AssignRole(ctx context.Context, principalID, roleID string) error {
	return c.do(ctx, http.MethodPost, itemPath(principals, principalID)+"/roles", map[string]string{"role_id": roleID}, nil)
}

func (c *Client) UnassignRole(ctx context.Context, principalID, roleID string) error {
	return c.do(ctx, http.MethodDelete, itemPath(principals, principalID)+"/roles/"+url.PathEscape(roleID), nil, nil)
}
