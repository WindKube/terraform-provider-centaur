package client

import (
	"context"
	"fmt"
	"net/http"
	"strings"
)

const grants = "grants"

// grantSecretKeys maps a secret OID prefix to the grant body key that carries it.
var grantSecretKeys = map[string]string{
	"ssr_": "static_secret_id",
	"gas_": "gcp_auth_secret_id",
	"gid_": "gcp_id_token_secret_id",
	"aas_": "aws_auth_secret_id",
	"ots_": "oauth_token_secret_id",
	"pgs_": "pg_dsn_secret_id",
	"hms_": "hmac_secret_id",
	"sks_": "ssh_key_secret_id",
}

type Grant struct {
	ID                 string  `json:"id"`
	PrincipalID        *string `json:"principal_id,omitempty"`
	RoleID             *string `json:"role_id,omitempty"`
	StaticSecretID     *string `json:"static_secret_id,omitempty"`
	GCPAuthSecretID    *string `json:"gcp_auth_secret_id,omitempty"`
	GCPIDTokenSecretID *string `json:"gcp_id_token_secret_id,omitempty"`
	AWSAuthSecretID    *string `json:"aws_auth_secret_id,omitempty"`
	OAuthTokenSecretID *string `json:"oauth_token_secret_id,omitempty"`
	PgDSNSecretID      *string `json:"pg_dsn_secret_id,omitempty"`
	HMACSecretID       *string `json:"hmac_secret_id,omitempty"`
	SSHKeySecretID     *string `json:"ssh_key_secret_id,omitempty"`
}

// SecretID returns whichever secret OID the grant carries.
func (g *Grant) SecretID() string {
	for _, id := range []*string{
		g.StaticSecretID, g.GCPAuthSecretID, g.GCPIDTokenSecretID, g.AWSAuthSecretID,
		g.OAuthTokenSecretID, g.PgDSNSecretID, g.HMACSecretID, g.SSHKeySecretID,
	} {
		if id != nil {
			return *id
		}
	}
	return ""
}

// GrantSecretKey returns the grant body key for a secret OID, e.g. static_secret_id for ssr_...
func GrantSecretKey(secretID string) (string, error) {
	for prefix, key := range grantSecretKeys {
		if strings.HasPrefix(secretID, prefix) {
			return key, nil
		}
	}
	return "", fmt.Errorf("%q is not a secret OID", secretID)
}

func (c *Client) GrantToRole(ctx context.Context, roleID, secretID string) (*Grant, error) {
	return c.createGrant(ctx, "role_id", roleID, secretID)
}

func (c *Client) GrantToPrincipal(ctx context.Context, principalID, secretID string) (*Grant, error) {
	return c.createGrant(ctx, "principal_id", principalID, secretID)
}

// createGrant is idempotent upstream: an existing grant for the pair is returned.
func (c *Client) createGrant(ctx context.Context, granteeKey, granteeID, secretID string) (*Grant, error) {
	key, err := GrantSecretKey(secretID)
	if err != nil {
		return nil, err
	}
	return write[Grant](ctx, c, http.MethodPost, collectionPath(grants), map[string]string{granteeKey: granteeID, key: secretID})
}

func (c *Client) GetGrant(ctx context.Context, id string) (*Grant, error) {
	return get[Grant](ctx, c, itemPath(grants, id))
}

func (c *Client) DeleteGrant(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, itemPath(grants, id), nil, nil)
}

func (c *Client) ListRoleGrants(ctx context.Context, roleID string) ([]Grant, error) {
	return list[Grant](ctx, c, itemPath(roles, roleID)+"/grants")
}

func (c *Client) ListPrincipalGrants(ctx context.Context, principalID string) ([]Grant, error) {
	return list[Grant](ctx, c, itemPath(principals, principalID)+"/grants")
}
