package provider

import (
	"context"
	"encoding/json"
	"os"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ provider.Provider = &CentaurProvider{}

type CentaurProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	APIKey   types.String `tfsdk:"api_key"`
	Headers  types.Map    `tfsdk:"headers"`
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &CentaurProvider{version: version}
	}
}

func (p *CentaurProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "centaur"
	resp.Version = p.version
}

func (p *CentaurProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage [Centaur](https://github.com/paradigmxyz/centaur) secrets, roles and grants through the Console admin API.\n\n" +
			"Authenticate with a Console API key whose owner is an active admin (Console → API Keys).",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Centaur Console, for example `https://console.example.com`. Can also be set with `CENTAUR_ENDPOINT`.",
				Optional:            true,
			},
			"api_key": schema.StringAttribute{
				MarkdownDescription: "Console API key (`iak_...`). Can also be set with `CENTAUR_API_KEY`.",
				Optional:            true,
				Sensitive:           true,
			},
			"headers": schema.MapAttribute{
				MarkdownDescription: "Extra headers sent on every request, for example Cloudflare Access service token headers (`CF-Access-Client-Id`, `CF-Access-Client-Secret`). " +
					"They cannot override `Authorization`, `Accept`, `User-Agent` or `Content-Type`. Can also be set with `CENTAUR_HEADERS` as a JSON object.",
				ElementType: types.StringType,
				Optional:    true,
				Sensitive:   true,
			},
		},
	}
}

func (p *CentaurProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	for name, v := range map[string]types.String{"endpoint": cfg.Endpoint, "api_key": cfg.APIKey} {
		if v.IsUnknown() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Unknown Centaur provider configuration",
				"The provider cannot be configured with a value that is only known after apply. Set it statically or through its environment variable.")
		}
	}
	if cfg.Headers.IsUnknown() {
		resp.Diagnostics.AddAttributeError(path.Root("headers"), "Unknown Centaur provider configuration",
			"The provider cannot be configured with a value that is only known after apply. Set it statically or through its environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	headers := map[string]string{}
	if !cfg.Headers.IsNull() {
		for k, v := range cfg.Headers.Elements() {
			s, ok := v.(types.String)
			if !ok || s.IsUnknown() || s.IsNull() {
				resp.Diagnostics.AddAttributeError(path.Root("headers").AtMapKey(k), "Invalid Centaur provider configuration",
					"Header values must be known, non-null strings.")
				continue
			}
			headers[k] = s.ValueString()
		}
	} else if env := os.Getenv("CENTAUR_HEADERS"); env != "" {
		if err := json.Unmarshal([]byte(env), &headers); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("headers"), "Invalid CENTAUR_HEADERS",
				"CENTAUR_HEADERS must be a JSON object of strings: "+err.Error())
		}
	}

	endpoint := stringWithEnv(cfg.Endpoint, "CENTAUR_ENDPOINT")
	apiKey := stringWithEnv(cfg.APIKey, "CENTAUR_API_KEY")
	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Missing Centaur endpoint",
			"Set the endpoint argument or the CENTAUR_ENDPOINT environment variable.")
	}
	if apiKey == "" {
		resp.Diagnostics.AddAttributeError(path.Root("api_key"), "Missing Centaur API key",
			"Set the api_key argument or the CENTAUR_API_KEY environment variable.")
	}
	if resp.Diagnostics.HasError() {
		return
	}

	c, err := client.New(endpoint, apiKey,
		client.WithUserAgent("terraform-provider-centaur/"+p.version), client.WithHeaders(headers))
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Invalid Centaur provider configuration", err.Error())
		return
	}
	resp.DataSourceData = c
	resp.ResourceData = c
}

func (p *CentaurProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewPrincipalRoleResource,
		NewPrincipalSandboxAccessResource,
		NewPrincipalSecretGrantResource,
		NewRoleResource,
		NewRoleSecretGrantResource,
		NewStaticSecretResource,
	}
}

func (p *CentaurProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewPrincipalDataSource,
		NewRoleDataSource,
		NewStaticSecretDataSource,
	}
}

func stringWithEnv(v types.String, env string) string {
	if !v.IsNull() {
		return v.ValueString()
	}
	return os.Getenv(env)
}
