package provider

import (
	"context"
	"fmt"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure        = &staticSecretDataSource{}
	_ datasource.DataSourceWithConfigValidators = &staticSecretDataSource{}
)

func NewStaticSecretDataSource() datasource.DataSource {
	return &staticSecretDataSource{}
}

type staticSecretDataSource struct {
	client *client.Client
}

func (d *staticSecretDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_static_secret"
}

func (d *staticSecretDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Computed: true}
	}
	strList := func(desc string) schema.ListAttribute {
		return schema.ListAttribute{MarkdownDescription: desc, ElementType: types.StringType, Computed: true}
	}
	boolean := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{MarkdownDescription: desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a Centaur static secret by OID or foreign_id. The secret value itself is never returned.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Secret OID (`ssr_...`). Exactly one of `id` and `foreign_id`.",
				Optional:            true,
				Computed:            true,
			},
			"foreign_id": schema.StringAttribute{
				MarkdownDescription: "Secret foreign_id.",
				Optional:            true,
				Computed:            true,
			},
			"name":        str("Display name."),
			"description": str("Description."),
			"labels": schema.MapAttribute{
				MarkdownDescription: "Labels.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"kind": str("Credential profile: `custom` or `github_token`."),
			"inject_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Header or query parameter the secret is injected as.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"header":      str("Header to set."),
					"query_param": str("Query parameter to set."),
					"formatter":   str("Template for the value."),
				},
			},
			"replace_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Placeholder substitution.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"proxy_value":   str("Placeholder value to replace."),
					"match_headers": strList("Headers searched for the placeholder."),
					"match_body":    boolean("Search the request body."),
					"match_path":    boolean("Search the request path."),
					"match_query":   boolean("Search the query string."),
					"require":       boolean("Fail requests that don't carry the placeholder."),
				},
			},
			"source": schema.SingleNestedAttribute{
				MarkdownDescription: "Where the proxy resolves the value from.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"type":            str("Backend type."),
					"var":             str("`env`: environment variable."),
					"secret_id":       str("`aws_sm`: secret ID or ARN."),
					"name":            str("`aws_ssm`: parameter name."),
					"region":          str("`aws_sm`, `aws_ssm`: AWS region."),
					"with_decryption": boolean("`aws_ssm`: decrypt `SecureString` parameters."),
					"secret_ref":      str("`1password`, `1password_connect`: secret reference."),
					"token_env":       str("`1password`, `1password_connect`: token environment variable."),
					"host_env":        str("`1password_connect`: Connect host environment variable."),
					"credential_id":   str("`token_broker`: broker credential."),
					"json_key":        str("Key picked out of a JSON value."),
					"ttl":             str("Cache duration."),
				},
			},
			"rules": schema.ListNestedAttribute{
				MarkdownDescription: "Ordered request rules.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"host":         str("Host matched."),
						"cidr":         str("Destination CIDR matched."),
						"http_methods": strList("Methods matched; empty matches all."),
						"paths":        strList("Path prefixes matched; empty matches all."),
					},
				},
			},
		},
	}
}

func (d *staticSecretDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("foreign_id")),
	}
}

func (d *staticSecretDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *staticSecretDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg staticSecretModel
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &cfg.ID)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("foreign_id"), &cfg.ForeignID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var s *client.StaticSecret
	var err error
	what := fmt.Sprintf("id %q", cfg.ID.ValueString())
	if !cfg.ID.IsNull() {
		s, err = d.client.GetStaticSecret(ctx, cfg.ID.ValueString())
	} else {
		what = fmt.Sprintf("foreign_id %q", cfg.ForeignID.ValueString())
		s, err = d.client.LookupStaticSecret(ctx, cfg.ForeignID.ValueString())
	}
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Static secret not found", fmt.Sprintf("No static secret with %s.", what))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading static secret", err.Error())
		return
	}

	m, diags := staticSecretFromAPI(ctx, s, staticSecretModel{
		ReplaceConfig: types.ObjectNull(replaceConfigAttrTypes),
		Source:        types.ObjectNull(sourceAttrTypes),
		Rules:         types.ListNull(ruleObjectType),
	})
	resp.Diagnostics.Append(diags...)
	src, ok := objectAs[sourceModel](ctx, m.Source, &resp.Diagnostics)
	m.Source = types.ObjectNull(sourceConfigAttrTypes)
	if ok {
		m.Source = objectFrom(ctx, sourceConfigAttrTypes, src.sourceConfigModel, &resp.Diagnostics)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
