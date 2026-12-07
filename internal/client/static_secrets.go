package client

import (
	"context"
	"net/http"
)

const staticSecrets = "static_secrets"

type InjectConfig struct {
	Header     *string `json:"header,omitempty"`
	QueryParam *string `json:"query_param,omitempty"`
	Formatter  *string `json:"formatter,omitempty"`
}

type ReplaceConfig struct {
	ProxyValue   string   `json:"proxy_value"`
	MatchHeaders []string `json:"match_headers,omitempty"`
	MatchBody    *bool    `json:"match_body,omitempty"`
	MatchPath    *bool    `json:"match_path,omitempty"`
	MatchQuery   *bool    `json:"match_query,omitempty"`
	Require      *bool    `json:"require,omitempty"`
}

// SecretSource says where a credential is resolved from. Secret is only sent
// for control_plane sources and is never returned.
type SecretSource struct {
	SourceType string         `json:"source_type"`
	Config     map[string]any `json:"config"`
	Secret     *string        `json:"secret,omitempty"`
}

type RequestRule struct {
	Host        *string  `json:"host,omitempty"`
	CIDR        *string  `json:"cidr,omitempty"`
	HTTPMethods []string `json:"http_methods,omitempty"`
	Paths       []string `json:"paths,omitempty"`
}

// StaticSecretInput is the full document a PUT replaces the secret with.
type StaticSecretInput struct {
	ForeignID     string         `json:"foreign_id"`
	Name          *string        `json:"name"`
	Description   *string        `json:"description"`
	Labels        Labels         `json:"labels"`
	Kind          string         `json:"kind,omitempty"`
	InjectConfig  *InjectConfig  `json:"inject_config,omitempty"`
	ReplaceConfig *ReplaceConfig `json:"replace_config,omitempty"`
	Source        *SecretSource  `json:"source,omitempty"`
	Rules         []RequestRule  `json:"rules"`
}

type StaticSecret struct {
	ID            string         `json:"id"`
	ForeignID     *string        `json:"foreign_id"`
	Name          *string        `json:"name"`
	Description   *string        `json:"description"`
	Labels        Labels         `json:"labels"`
	Kind          string         `json:"kind"`
	InjectConfig  *InjectConfig  `json:"inject_config"`
	ReplaceConfig *ReplaceConfig `json:"replace_config"`
	Source        *SecretSource  `json:"source"`
	Rules         []RequestRule  `json:"rules"`
}

// GetStaticSecret fetches a static secret by OID (ssr_...).
func (c *Client) GetStaticSecret(ctx context.Context, id string) (*StaticSecret, error) {
	return get[StaticSecret](ctx, c, itemPath(staticSecrets, id))
}

func (c *Client) LookupStaticSecret(ctx context.Context, foreignID string) (*StaticSecret, error) {
	return get[StaticSecret](ctx, c, lookupPath(staticSecrets, foreignID))
}

// PutStaticSecret replaces the secret addressed by id with in. An OID only
// updates; a foreign_id upserts, so resources look it up before creating.
func (c *Client) PutStaticSecret(ctx context.Context, id string, in StaticSecretInput) (*StaticSecret, error) {
	return write[StaticSecret](ctx, c, http.MethodPut, itemPath(staticSecrets, id), in)
}

func (c *Client) DeleteStaticSecret(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, itemPath(staticSecrets, id), nil, nil)
}

func (c *Client) ListStaticSecrets(ctx context.Context) ([]StaticSecret, error) {
	return list[StaticSecret](ctx, c, collectionPath(staticSecrets))
}
