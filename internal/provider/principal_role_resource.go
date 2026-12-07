package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithImportState = &principalRoleResource{}

func NewPrincipalRoleResource() resource.Resource {
	return &principalRoleResource{}
}

type principalRoleResource struct {
	client *client.Client
}

type principalRoleModel struct {
	ID          types.String `tfsdk:"id"`
	PrincipalID types.String `tfsdk:"principal_id"`
	RoleID      types.String `tfsdk:"role_id"`
}

func (r *principalRoleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_principal_role"
}

func (r *principalRoleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Assigns a role to a principal. Changing either side replaces the assignment.\n\n" +
			"Create fails if the principal already holds the role; import it instead. New principals already hold the default role (`infra`), " +
			"and removing that assignment is permanent: Centaur only applies default roles when it creates a principal.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "`<principal_id>/<role_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"principal_id": schema.StringAttribute{
				MarkdownDescription: "Principal OID (`prn_...`).",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{oidValidator(principalOIDPrefix)},
			},
			"role_id": schema.StringAttribute{
				MarkdownDescription: "Role OID (`role_...`).",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{oidValidator(roleOIDPrefix)},
			},
		},
	}
}

func (r *principalRoleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (r *principalRoleResource) holds(ctx context.Context, principalID, roleID string) (bool, error) {
	roles, err := r.client.ListPrincipalRoles(ctx, principalID)
	if err != nil {
		return false, err
	}
	for _, role := range roles {
		if role.ID == roleID {
			return true, nil
		}
	}
	return false, nil
}

func (r *principalRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan principalRoleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	principalID, roleID := plan.PrincipalID.ValueString(), plan.RoleID.ValueString()
	id := principalID + "/" + roleID

	held, err := r.holds(ctx, principalID, roleID)
	if err != nil {
		resp.Diagnostics.AddError("Listing principal roles failed", err.Error())
		return
	}
	if held {
		resp.Diagnostics.AddError("Role already assigned",
			fmt.Sprintf("Principal %s already holds role %s. Import it instead of creating it: terraform import <address> %s", principalID, roleID, id))
		return
	}
	if err := r.client.AssignRole(ctx, principalID, roleID); err != nil {
		resp.Diagnostics.AddError("Assigning role failed", err.Error())
		return
	}
	plan.ID = types.StringValue(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *principalRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state principalRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	held, err := r.holds(ctx, state.PrincipalID.ValueString(), state.RoleID.ValueString())
	if client.IsNotFound(err) || (err == nil && !held) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Listing principal roles failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *principalRoleResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
	// Every attribute requires replacement.
}

func (r *principalRoleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state principalRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.UnassignRole(ctx, state.PrincipalID.ValueString(), state.RoleID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Unassigning role failed", err.Error())
	}
}

func (r *principalRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	principalRef, roleRef, ok := strings.Cut(strings.TrimSpace(req.ID), "/")
	if !ok || principalRef == "" || roleRef == "" {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Expected <principal>/<role>, each an OID or foreign_id; got %q.", req.ID))
		return
	}
	principalID, err := resolvePrincipalID(ctx, r.client, principalRef)
	if err != nil {
		resp.Diagnostics.AddError("Importing role assignment failed", err.Error())
		return
	}
	roleID, err := resolveRoleID(ctx, r.client, roleRef)
	if err != nil {
		resp.Diagnostics.AddError("Importing role assignment failed", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &principalRoleModel{
		ID:          types.StringValue(principalID + "/" + roleID),
		PrincipalID: types.StringValue(principalID),
		RoleID:      types.StringValue(roleID),
	})...)
}
