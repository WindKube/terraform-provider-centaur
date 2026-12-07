package provider

import (
	"context"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSourceWithConfigValidators = &principalDataSource{}

func NewPrincipalDataSource() datasource.DataSource {
	return &principalDataSource{}
}

type principalDataSource struct {
	client *client.Client
}

type principalDataSourceModel struct {
	ID                    types.String `tfsdk:"id"`
	ForeignID             types.String `tfsdk:"foreign_id"`
	Name                  types.String `tfsdk:"name"`
	Labels                types.Map    `tfsdk:"labels"`
	RepoCache             types.String `tfsdk:"repo_cache"`
	ObservabilityEnabled  types.Bool   `tfsdk:"observability_enabled"`
	SessionsReadEnabled   types.Bool   `tfsdk:"sessions_read_enabled"`
	WorkflowsReadEnabled  types.Bool   `tfsdk:"workflows_read_enabled"`
	WorkflowsWriteEnabled types.Bool   `tfsdk:"workflows_write_enabled"`
	RoleIDs               types.Set    `tfsdk:"role_ids"`
}

func (d *principalDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_principal"
}

func (d *principalDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a Centaur principal by OID or foreign_id. Centaur creates principals on first use " +
			"(`slack-channel-<channel>`, `slack-user-<team>-<user>`, workflow principals, ...), so Terraform only reads them.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Principal OID (`prn_...`). Exactly one of `id` and `foreign_id` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"foreign_id": schema.StringAttribute{
				MarkdownDescription: "Principal foreign_id, for example `slack-channel-c0513az0a9l`. Exactly one of `id` and `foreign_id` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name.",
				Computed:            true,
			},
			"labels": schema.MapAttribute{
				MarkdownDescription: "Labels, without the `centaur.sandbox_repo_cache` label the API folds in (see `repo_cache`). Non-string values are returned as strings.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"repo_cache": schema.StringAttribute{
				MarkdownDescription: "Sandbox repository cache access: `none`, `public` or `all`.",
				Computed:            true,
			},
			"observability_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether sandboxes may read observability data.",
				Computed:            true,
			},
			"sessions_read_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether sandboxes may read sessions.",
				Computed:            true,
			},
			"workflows_read_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether sandboxes may read workflows.",
				Computed:            true,
			},
			"workflows_write_enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether sandboxes may write workflows.",
				Computed:            true,
			},
			"role_ids": schema.SetAttribute{
				MarkdownDescription: "OIDs of the roles assigned to the principal.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *principalDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("foreign_id")),
	}
}

func (d *principalDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *principalDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg principalDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var p *client.Principal
	var err error
	ref := cfg.ID.ValueString()
	if ref != "" {
		p, err = d.client.GetPrincipal(ctx, ref)
	} else {
		ref = cfg.ForeignID.ValueString()
		p, err = d.client.LookupPrincipal(ctx, ref)
	}
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Principal not found", "No Centaur principal matches "+ref+". Centaur creates principals on first use.")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading principal failed", err.Error())
		return
	}
	roles, err := d.client.ListPrincipalRoles(ctx, p.ID)
	if err != nil {
		resp.Diagnostics.AddError("Reading principal roles failed", err.Error())
		return
	}
	roleIDs := make([]string, len(roles))
	for i, r := range roles {
		roleIDs[i] = r.ID
	}

	labels, diags := labelsValue(ctx, principalLabels(p))
	resp.Diagnostics.Append(diags...)
	roleSet, diags := types.SetValueFrom(ctx, types.StringType, roleIDs)
	resp.Diagnostics.Append(diags...)
	state := principalDataSourceModel{
		ID:                    types.StringValue(p.ID),
		ForeignID:             types.StringPointerValue(p.ForeignID),
		Name:                  types.StringPointerValue(p.Name),
		Labels:                labels,
		RepoCache:             types.StringValue(p.SandboxRepoCache),
		ObservabilityEnabled:  types.BoolValue(p.SandboxObservabilityEnabled),
		SessionsReadEnabled:   types.BoolValue(p.SandboxSessionsReadEnabled),
		WorkflowsReadEnabled:  types.BoolValue(p.SandboxWorkflowsReadEnabled),
		WorkflowsWriteEnabled: types.BoolValue(p.SandboxWorkflowsWriteEnabled),
		RoleIDs:               roleSet,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
