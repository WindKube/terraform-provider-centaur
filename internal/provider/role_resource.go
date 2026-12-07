package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithImportState = &roleResource{}

	foreignIDPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
)

func NewRoleResource() resource.Resource {
	return &roleResource{}
}

type roleResource struct {
	client *client.Client
}

type roleResourceModel struct {
	ID        types.String `tfsdk:"id"`
	ForeignID types.String `tfsdk:"foreign_id"`
	Name      types.String `tfsdk:"name"`
	Labels    types.Map    `tfsdk:"labels"`
}

func (r *roleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_role"
}

func (r *roleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Centaur role. Grant secrets to it with `centaur_role_secret_grant` and assign it with `centaur_principal_role`.\n\n" +
			"Create fails if a role with the foreign_id already exists; import it instead. Destroying a role also removes its grants and assignments.\n\n" +
			"Reference the `infra` role with the `centaur_role` data source instead of this resource: api-rs rewrites its name and labels on every start, " +
			"and destroying it removes every principal's default access.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Role OID (`role_...`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"foreign_id": schema.StringAttribute{
				MarkdownDescription: "Unique, URL-safe key (`A-Za-z0-9-._~`), not starting with `role_`. Changing it replaces the role.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          foreignIDValidators(roleOIDPrefix),
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name. Removing it clears the name.",
				Optional:            true,
			},
			"labels": schema.MapAttribute{
				MarkdownDescription: "Labels. Removing them clears the role's labels.",
				ElementType:         types.StringType,
				Optional:            true,
			},
		},
	}
}

func foreignIDValidators(oidPrefix string) []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(foreignIDPattern, "must contain only A-Z, a-z, 0-9, '-', '.', '_' and '~'"),
		noPrefix{oidPrefix},
	}
}

type noPrefix struct{ prefix string }

func (v noPrefix) Description(context.Context) string {
	return fmt.Sprintf("must not start with %q", v.prefix)
}

func (v noPrefix) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v noPrefix) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if strings.HasPrefix(req.ConfigValue.ValueString(), v.prefix) {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid foreign_id", "The foreign_id "+v.Description(ctx)+", which is reserved for OIDs.")
	}
}

func (r *roleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (m *roleResourceModel) input(ctx context.Context) (client.RoleInput, error) {
	in := client.RoleInput{ForeignID: m.ForeignID.ValueString(), Name: m.Name.ValueStringPointer(), Labels: client.Labels{}}
	if diags := m.Labels.ElementsAs(ctx, (*map[string]string)(&in.Labels), false); diags.HasError() {
		return in, fmt.Errorf("reading labels: %v", diags)
	}
	return in, nil
}

// set copies the role into the model. Empty labels stay null when they were not configured.
func (m *roleResourceModel) set(ctx context.Context, role *client.Role) error {
	m.ID = types.StringValue(role.ID)
	m.ForeignID = types.StringPointerValue(role.ForeignID)
	m.Name = types.StringPointerValue(role.Name)
	if len(role.Labels) == 0 && m.Labels.IsNull() {
		return nil
	}
	labels, diags := labelsValue(ctx, role.Labels)
	if diags.HasError() {
		return fmt.Errorf("reading labels: %v", diags)
	}
	m.Labels = labels
	return nil
}

func (r *roleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fid := plan.ForeignID.ValueString()

	existing, err := r.client.LookupRole(ctx, fid)
	switch {
	case err == nil:
		resp.Diagnostics.AddAttributeError(path.Root("foreign_id"), "Role already exists",
			fmt.Sprintf("Role %q already exists as %s. Import it instead of creating it: terraform import <address> %s", fid, existing.ID, fid))
		return
	case !client.IsNotFound(err):
		resp.Diagnostics.AddError("Looking up role failed", err.Error())
		return
	}

	in, err := plan.input(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid role", err.Error())
		return
	}
	role, err := r.client.PutRole(ctx, fid, in)
	if err != nil {
		resp.Diagnostics.AddError("Creating role failed", err.Error())
		return
	}
	if err := plan.set(ctx, role); err != nil {
		resp.Diagnostics.AddError("Reading role failed", err.Error())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	role, err := r.client.GetRole(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading role failed", err.Error())
		return
	}
	if err := state.set(ctx, role); err != nil {
		resp.Diagnostics.AddError("Reading role failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *roleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state roleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	in, err := plan.input(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Invalid role", err.Error())
		return
	}
	role, err := r.client.PutRole(ctx, state.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Updating role failed", err.Error())
		return
	}
	if err := plan.set(ctx, role); err != nil {
		resp.Diagnostics.AddError("Reading role failed", err.Error())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *roleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state roleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteRole(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting role failed", err.Error())
	}
}

func (r *roleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := resolveRoleID(ctx, r.client, strings.TrimSpace(req.ID))
	if err != nil {
		resp.Diagnostics.AddError("Importing role failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}
