package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	principalOIDPrefix = "prn_"
	roleOIDPrefix      = "role_"
	grantOIDPrefix     = "grant_"
	staticSecretPrefix = "ssr_"

	// repoCacheLabel is folded into every principal's labels by the bearer API.
	repoCacheLabel = "centaur.sandbox_repo_cache"
)

func providerClient(data any, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(*client.Client)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("expected *client.Client, got %T", data))
		return nil
	}
	return c
}

func labelsValue(ctx context.Context, labels client.Labels) (types.Map, diag.Diagnostics) {
	if labels == nil {
		labels = client.Labels{}
	}
	return types.MapValueFrom(ctx, types.StringType, map[string]string(labels))
}

func principalLabels(p *client.Principal) client.Labels {
	out := make(client.Labels, len(p.Labels))
	for k, v := range p.Labels {
		if k != repoCacheLabel {
			out[k] = v
		}
	}
	return out
}

// resolvePrincipalID turns a principal OID or foreign_id into its OID.
func resolvePrincipalID(ctx context.Context, c *client.Client, ref string) (string, error) {
	if strings.HasPrefix(ref, principalOIDPrefix) {
		return ref, nil
	}
	p, err := c.LookupPrincipal(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("looking up principal %q: %w", ref, err)
	}
	return p.ID, nil
}

// resolveRoleID turns a role OID or foreign_id into its OID.
func resolveRoleID(ctx context.Context, c *client.Client, ref string) (string, error) {
	if strings.HasPrefix(ref, roleOIDPrefix) {
		return ref, nil
	}
	r, err := c.LookupRole(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("looking up role %q: %w", ref, err)
	}
	return r.ID, nil
}

// resolveStaticSecretID turns a static secret OID or foreign_id into its OID.
func resolveStaticSecretID(ctx context.Context, c *client.Client, ref string) (string, error) {
	if strings.HasPrefix(ref, staticSecretPrefix) {
		return ref, nil
	}
	s, err := c.LookupStaticSecret(ctx, ref)
	if err != nil {
		return "", fmt.Errorf("looking up static secret %q: %w", ref, err)
	}
	return s.ID, nil
}

func oidValidator(prefix string) validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^`+regexp.QuoteMeta(prefix)+`\S+$`), "must be an OID starting with "+prefix)
}
