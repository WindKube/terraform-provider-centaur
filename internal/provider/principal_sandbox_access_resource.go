package provider

import (
	"context"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithImportState = &principalSandboxAccessResource{}

func NewPrincipalSandboxAccessResource() resource.Resource {
	return &principalSandboxAccessResource{}
}

type principalSandboxAccessResource struct {
	client *client.Client
}

type principalSandboxAccessModel struct {
	ID                    types.String `tfsdk:"id"`
	PrincipalID           types.String `tfsdk:"principal_id"`
	RepoCache             types.String `tfsdk:"repo_cache"`
	ObservabilityEnabled  types.Bool   `tfsdk:"observability_enabled"`
	SessionsReadEnabled   types.Bool   `tfsdk:"sessions_read_enabled"`
	WorkflowsReadEnabled  types.Bool   `tfsdk:"workflows_read_enabled"`
	WorkflowsWriteEnabled types.Bool   `tfsdk:"workflows_write_enabled"`
}

func (r *principalSandboxAccessResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_principal_sandbox_access"
}

func (r *principalSandboxAccessResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	flag := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{
			MarkdownDescription: desc + " Left as it is when unset.",
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the sandbox access settings of an existing principal. Only the configured settings are written; the others keep their current values.\n\n" +
			"~> **Destroy does not reset anything.** It only removes the resource from state and leaves the principal's settings as they are: " +
			"the API cannot read the Console's defaults, so there is nothing reliable to reset to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Same as `principal_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"principal_id": schema.StringAttribute{
				MarkdownDescription: "Principal OID (`prn_...`). Writes go by OID, so a wrong ID fails instead of creating a principal.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{oidValidator(principalOIDPrefix)},
			},
			"repo_cache": schema.StringAttribute{
				MarkdownDescription: "Repository cache access in sandboxes: `none`, `public` or `all`. Left as it is when unset.",
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:          []validator.String{stringvalidator.OneOf("none", "public", "all")},
			},
			"observability_enabled":   flag("Whether sandboxes may read observability data."),
			"sessions_read_enabled":   flag("Whether sandboxes may read sessions."),
			"workflows_read_enabled":  flag("Whether sandboxes may read workflows."),
			"workflows_write_enabled": flag("Whether sandboxes may write workflows."),
		},
	}
}

func (r *principalSandboxAccessResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func knownString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return v.ValueStringPointer()
}

func knownBool(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	return v.ValueBoolPointer()
}

func (m *principalSandboxAccessModel) set(p *client.Principal) {
	m.ID = types.StringValue(p.ID)
	m.PrincipalID = types.StringValue(p.ID)
	m.RepoCache = types.StringValue(p.SandboxRepoCache)
	m.ObservabilityEnabled = types.BoolValue(p.SandboxObservabilityEnabled)
	m.SessionsReadEnabled = types.BoolValue(p.SandboxSessionsReadEnabled)
	m.WorkflowsReadEnabled = types.BoolValue(p.SandboxWorkflowsReadEnabled)
	m.WorkflowsWriteEnabled = types.BoolValue(p.SandboxWorkflowsWriteEnabled)
}

func (r *principalSandboxAccessResource) write(ctx context.Context, plan *principalSandboxAccessModel) error {
	p, err := r.client.UpdatePrincipalSandboxAccess(ctx, plan.PrincipalID.ValueString(), client.SandboxAccess{
		RepoCache:             knownString(plan.RepoCache),
		ObservabilityEnabled:  knownBool(plan.ObservabilityEnabled),
		SessionsReadEnabled:   knownBool(plan.SessionsReadEnabled),
		WorkflowsReadEnabled:  knownBool(plan.WorkflowsReadEnabled),
		WorkflowsWriteEnabled: knownBool(plan.WorkflowsWriteEnabled),
	})
	if err != nil {
		return err
	}
	plan.set(p)
	return nil
}

func (r *principalSandboxAccessResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan principalSandboxAccessModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Updating principal sandbox access failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *principalSandboxAccessResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state principalSandboxAccessModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetPrincipal(ctx, state.PrincipalID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading principal failed", err.Error())
		return
	}
	state.set(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *principalSandboxAccessResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan principalSandboxAccessModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Updating principal sandbox access failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *principalSandboxAccessResource) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {
	// The principal's settings are left as they are; see the resource description.
}

func (r *principalSandboxAccessResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := resolvePrincipalID(ctx, r.client, strings.TrimSpace(req.ID))
	if err != nil {
		resp.Diagnostics.AddError("Importing principal sandbox access failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &principalSandboxAccessModel{
		ID:                    types.StringValue(id),
		PrincipalID:           types.StringValue(id),
		RepoCache:             types.StringNull(),
		ObservabilityEnabled:  types.BoolNull(),
		SessionsReadEnabled:   types.BoolNull(),
		WorkflowsReadEnabled:  types.BoolNull(),
		WorkflowsWriteEnabled: types.BoolNull(),
	})...)
}
