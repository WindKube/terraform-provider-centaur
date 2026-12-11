package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"os"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var _ provider.Provider = &CentaurProvider{}

type CentaurProvider struct {
	version string
}

type providerModel struct {
	Endpoint types.String `tfsdk:"endpoint"`
	APIKey   types.String `tfsdk:"api_key"`
	HTTP     types.Object `tfsdk:"http"`
}

type httpModel struct {
	Headers types.Map    `tfsdk:"headers"`
	Host    types.String `tfsdk:"host"`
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
			"http": schema.SingleNestedAttribute{
				MarkdownDescription: "HTTP settings for requests to the Console.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"headers": schema.MapAttribute{
						MarkdownDescription: "Extra headers sent on every request, for example Cloudflare Access service token headers (`CF-Access-Client-Id`, `CF-Access-Client-Secret`). " +
							"They cannot override `Authorization`, `Accept`, `User-Agent` or `Content-Type`; set `Host` with `host`. Can also be set with `CENTAUR_HEADERS` as a JSON object.",
						ElementType: types.StringType,
						Optional:    true,
						Sensitive:   true,
					},
					"host": schema.StringAttribute{
						MarkdownDescription: "Host header sent instead of the endpoint's host, for example `console.example.com`; connections still go to `endpoint`. " +
							"For an `https` endpoint it is also the TLS server name the certificate is checked against. " +
							"Mainly for testing: reaching a Console through an IP, a port-forward or an ingress before DNS exists, or one virtual host behind a shared ingress. " +
							"Can also be set with `CENTAUR_HOST_HEADER`.",
						Optional: true,
					},
				},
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
			unknown(&resp.Diagnostics, path.Root(name))
		}
	}
	var httpCfg httpModel
	if cfg.HTTP.IsUnknown() {
		unknown(&resp.Diagnostics, path.Root("http"))
	} else if !cfg.HTTP.IsNull() {
		resp.Diagnostics.Append(cfg.HTTP.As(ctx, &httpCfg, basetypes.ObjectAsOptions{})...)
	} else {
		httpCfg = httpModel{Headers: types.MapNull(types.StringType), Host: types.StringNull()}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if httpCfg.Headers.IsUnknown() {
		unknown(&resp.Diagnostics, path.Root("http").AtName("headers"))
	}
	if httpCfg.Host.IsUnknown() {
		unknown(&resp.Diagnostics, path.Root("http").AtName("host"))
	}
	if resp.Diagnostics.HasError() {
		return
	}

	headers := map[string]string{}
	if !httpCfg.Headers.IsNull() {
		for k, v := range httpCfg.Headers.Elements() {
			s, ok := v.(types.String)
			if !ok || s.IsUnknown() || s.IsNull() {
				resp.Diagnostics.AddAttributeError(path.Root("http").AtName("headers").AtMapKey(k), "Invalid Centaur provider configuration",
					"Header values must be known, non-null strings.")
				continue
			}
			headers[k] = s.ValueString()
		}
	} else if env := os.Getenv("CENTAUR_HEADERS"); env != "" {
		if err := json.Unmarshal([]byte(env), &headers); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("http").AtName("headers"), "Invalid CENTAUR_HEADERS",
				"CENTAUR_HEADERS must be a JSON object of strings: "+err.Error())
		}
	}
	for k := range headers {
		if http.CanonicalHeaderKey(k) == "Host" {
			resp.Diagnostics.AddAttributeError(path.Root("http").AtName("headers").AtMapKey(k), "Invalid Centaur provider configuration",
				"Go's HTTP client never sends a Host entry from headers. Set http.host (or CENTAUR_HOST_HEADER) instead.")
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
		client.WithUserAgent("terraform-provider-centaur/"+p.version), client.WithHeaders(headers),
		client.WithHost(stringWithEnv(httpCfg.Host, "CENTAUR_HOST_HEADER")))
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

func unknown(diags *diag.Diagnostics, p path.Path) {
	diags.AddAttributeError(p, "Unknown Centaur provider configuration",
		"The provider cannot be configured with a value that is only known after apply. Set it statically or through its environment variable.")
}

func stringWithEnv(v types.String, env string) string {
	if !v.IsNull() {
		return v.ValueString()
	}
	return os.Getenv(env)
}
