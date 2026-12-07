package provider

import (
	"context"
	"regexp"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

const unitProviderConfig = `
provider "centaur" {
  endpoint = "http://127.0.0.1:1"
  api_key  = "iak_unit"
}
`

func TestStaticSecretValidation(t *testing.T) {
	env := `source = { type = "env", var = "X" }`
	inject := `inject_config = { header = "X-Token" }`
	rule := `rules = [{ host = "example.com" }]`

	for _, tc := range []struct {
		name, body, wantErr string
	}{
		{"infra foreign_id", `foreign_id = "infra-github"` + "\n" + inject + "\n" + env, `api-rs owns`},
		{"oid foreign_id", `foreign_id = "ssr_x"` + "\n" + inject + "\n" + env, `reserved for OIDs`},
		{"unsafe foreign_id", `foreign_id = "a/b"` + "\n" + inject + "\n" + env, `must contain only`},
		{"no inject or replace", `foreign_id = "a"` + "\n" + env, `needs one of inject_config or replace_config`},
		{"inject and replace", `foreign_id = "a"` + "\n" + inject + "\n" + `replace_config = { proxy_value = "P" }` + "\n" + env, `cannot be specified when`},
		{"header and query_param", `foreign_id = "a"` + "\n" + `inject_config = { header = "H", query_param = "q" }` + "\n" + env, `exactly one of header and query_param`},
		{"host and cidr", `foreign_id = "a"` + "\n" + inject + "\n" + env + "\n" + `rules = [{ host = "a.com", cidr = "10.0.0.0/8" }]`, `exactly one of host and cidr`},
		{"bad method", `foreign_id = "a"` + "\n" + inject + "\n" + env + "\n" + `rules = [{ host = "a.com", http_methods = ["FETCH"] }]`, `value must be one of`},
		{"bad path", `foreign_id = "a"` + "\n" + inject + "\n" + env + "\n" + `rules = [{ host = "a.com", paths = ["v1"] }]`, `must start with /`},
		{"env without var", `foreign_id = "a"` + "\n" + inject + "\n" + `source = { type = "env" }`, `source.var is required`},
		{"env with region", `foreign_id = "a"` + "\n" + inject + "\n" + `source = { type = "env", var = "X", region = "eu" }`, `source.region cannot be set`},
		{"value on env", `foreign_id = "a"` + "\n" + inject + "\n" + `source = { type = "env", var = "X", value = "v" }`, `only allowed when source.type is "control_plane"`},
		{"control_plane without value", `foreign_id = "a"` + "\n" + inject + "\n" + `source = { type = "control_plane" }`, `exactly one of source.value and source.value_wo`},
		{"control_plane ttl", `foreign_id = "a"` + "\n" + inject + "\n" + `source = { type = "control_plane", value = "v", ttl = "5m" }`, `source.ttl cannot be set`},
		{"version without value_wo", `foreign_id = "a"` + "\n" + inject + "\n" + `source = { type = "control_plane", value = "v", value_wo_version = 1 }`, `only together with value_wo`},
		{"github_token inject", `foreign_id = "a"` + "\n" + `kind = "github_token"` + "\n" + inject + "\n" + env, `inject_config not allowed`},
		{"github_token custom replace", `foreign_id = "a"` + "\n" + `kind = "github_token"` + "\n" + `replace_config = { proxy_value = "TOKEN" }` + "\n" + env, `Invalid replace_config for github_token`},
		{"github_token other host", `foreign_id = "a"` + "\n" + `kind = "github_token"` + "\n" + env + "\n" + rule, `Invalid rule for github_token`},
		{"github_token empty rules", `foreign_id = "a"` + "\n" + `kind = "github_token"` + "\n" + env + "\n" + `rules = []`, `Omit rules`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      unitProviderConfig + "resource \"centaur_static_secret\" \"t\" {\n" + tc.body + "\n}",
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(tc.wantErr),
				}},
			})
		})
	}
}

func TestStaticSecretFromAPIKeepsNullAndEmptyLists(t *testing.T) {
	ctx := context.Background()
	empty := types.ListValueMust(types.StringType, []attr.Value{})
	priorRules, d := types.ListValueFrom(ctx, ruleObjectType, []ruleModel{
		{Host: types.StringValue("a.com"), CIDR: types.StringNull(), HTTPMethods: empty, Paths: types.ListNull(types.StringType)},
	})
	if d.HasError() {
		t.Fatal(d)
	}
	s := &client.StaticSecret{
		ID: "ssr_1", Kind: "custom",
		Source: &client.SecretSource{SourceType: "aws_ssm", Config: map[string]any{"name": "/p", "with_decryption": "true", "ttl": float64(60)}},
		Rules:  []client.RequestRule{{Host: ptr("a.com"), HTTPMethods: []string{}, Paths: []string{}}},
	}
	m, d := staticSecretFromAPI(ctx, s, staticSecretModel{
		Rules: priorRules, Source: types.ObjectNull(sourceAttrTypes), ReplaceConfig: types.ObjectNull(replaceConfigAttrTypes),
	})
	if d.HasError() {
		t.Fatal(d)
	}
	rules := listAs[ruleModel](ctx, m.Rules, &d)
	if rules[0].HTTPMethods.IsNull() || len(rules[0].HTTPMethods.Elements()) != 0 {
		t.Errorf("http_methods = %v, want []", rules[0].HTTPMethods)
	}
	if !rules[0].Paths.IsNull() {
		t.Errorf("paths = %v, want null", rules[0].Paths)
	}
	src, _ := objectAs[sourceModel](ctx, m.Source, &d)
	if !src.WithDecryption.ValueBool() || src.TTL.ValueString() != "60" || src.Name.ValueString() != "/p" {
		t.Errorf("source = %+v", src)
	}
	if m.Labels.IsNull() || !m.InjectConfig.IsNull() || !m.ReplaceConfig.IsNull() {
		t.Errorf("labels %v, inject %v, replace %v", m.Labels, m.InjectConfig, m.ReplaceConfig)
	}
}
