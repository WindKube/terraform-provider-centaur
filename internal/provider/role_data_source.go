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

var _ datasource.DataSourceWithConfigValidators = &roleDataSource{}

func NewRoleDataSource() datasource.DataSource {
	return &roleDataSource{}
}

type roleDataSource struct {
	client *client.Client
}

type roleDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	ForeignID types.String `tfsdk:"foreign_id"`
	Name      types.String `tfsdk:"name"`
	Labels    types.Map    `tfsdk:"labels"`
}

func (d *roleDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (d *roleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a Centaur role by OID or foreign_id. Use it to reference roles Terraform does not manage, such as the `infra` role that api-rs owns.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Role OID (`role_...`). Exactly one of `id` and `foreign_id` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"foreign_id": schema.StringAttribute{
				MarkdownDescription: "Role foreign_id, for example `infra`. Exactly one of `id` and `foreign_id` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name.",
				Computed:            true,
			},
			"labels": schema.MapAttribute{
				MarkdownDescription: "Labels. Non-string values are returned as strings.",
				ElementType:         types.StringType,
				Computed:            true,
			},
		},
	}
}

func (d *roleDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("foreign_id")),
	}
}

func (d *roleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (d *roleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg roleDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var role *client.Role
	var err error
	ref := cfg.ID.ValueString()
	if ref != "" {
		role, err = d.client.GetRole(ctx, ref)
	} else {
		ref = cfg.ForeignID.ValueString()
		role, err = d.client.LookupRole(ctx, ref)
	}
	if client.IsNotFound(err) {
		resp.Diagnostics.AddError("Role not found", "No Centaur role matches "+ref+".")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading role failed", err.Error())
		return
	}

	labels, diags := labelsValue(ctx, role.Labels)
	resp.Diagnostics.Append(diags...)
	state := roleDataSourceModel{
		ID:        types.StringValue(role.ID),
		ForeignID: types.StringPointerValue(role.ForeignID),
		Name:      types.StringPointerValue(role.Name),
		Labels:    labels,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
