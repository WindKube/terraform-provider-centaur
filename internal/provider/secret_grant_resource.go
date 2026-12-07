package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithImportState = &secretGrantResource{}

// grantee describes the side of a grant that receives the secret.
type grantee struct {
	noun      string
	attr      string
	oidPrefix string
	resolve   func(context.Context, *client.Client, string) (string, error)
	list      func(*client.Client, context.Context, string) ([]client.Grant, error)
	grant     func(*client.Client, context.Context, string, string) (*client.Grant, error)
	idOf      func(*client.Grant) *string
}

var (
	roleGrantee = grantee{
		noun: "role", attr: "role_id", oidPrefix: roleOIDPrefix,
		resolve: resolveRoleID,
		list:    (*client.Client).ListRoleGrants,
		grant:   (*client.Client).GrantToRole,
		idOf:    func(g *client.Grant) *string { return g.RoleID },
	}
	principalGrantee = grantee{
		noun: "principal", attr: "principal_id", oidPrefix: principalOIDPrefix,
		resolve: resolvePrincipalID,
		list:    (*client.Client).ListPrincipalGrants,
		grant:   (*client.Client).GrantToPrincipal,
		idOf:    func(g *client.Grant) *string { return g.PrincipalID },
	}
)

func NewRoleSecretGrantResource() resource.Resource {
	return &secretGrantResource{grantee: roleGrantee}
}

func NewPrincipalSecretGrantResource() resource.Resource {
	return &secretGrantResource{grantee: principalGrantee}
}

type secretGrantResource struct {
	grantee grantee
	client  *client.Client
}

type secretGrantModel struct {
	ID        types.String
	GranteeID types.String
	SecretID  types.String
}

func (r *secretGrantResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.grantee.noun + "_secret_grant"
}

func (r *secretGrantResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	g := r.grantee
	resp.Schema = schema.Schema{
		MarkdownDescription: fmt.Sprintf("Grants a static secret to a %[1]s. Grants cannot be updated: changing either side replaces the grant.\n\n"+
			"Create fails if the %[1]s already holds a grant for the secret, for example one made in the Console; import it instead.", g.noun),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Grant OID (`grant_...`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			g.attr: schema.StringAttribute{
				MarkdownDescription: fmt.Sprintf("OID of the %s (`%s...`) that receives the secret.", g.noun, g.oidPrefix),
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{oidValidator(g.oidPrefix)},
			},
			"secret_id": schema.StringAttribute{
				MarkdownDescription: "OID of the static secret (`ssr_...`).",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{oidValidator(staticSecretPrefix)},
			},
		},
	}
}

func (r *secretGrantResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (r *secretGrantResource) get(ctx context.Context, src interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}, m *secretGrantModel) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(src.GetAttribute(ctx, path.Root("id"), &m.ID)...)
	diags.Append(src.GetAttribute(ctx, path.Root(r.grantee.attr), &m.GranteeID)...)
	diags.Append(src.GetAttribute(ctx, path.Root("secret_id"), &m.SecretID)...)
	return diags
}

func (r *secretGrantResource) set(ctx context.Context, state *tfsdk.State, g *client.Grant) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(state.SetAttribute(ctx, path.Root("id"), g.ID)...)
	diags.Append(state.SetAttribute(ctx, path.Root(r.grantee.attr), types.StringPointerValue(r.grantee.idOf(g)))...)
	diags.Append(state.SetAttribute(ctx, path.Root("secret_id"), g.SecretID())...)
	return diags
}

// find returns the grantee's grant for the secret, or nil.
func (r *secretGrantResource) find(ctx context.Context, granteeID, secretID string) (*client.Grant, error) {
	grants, err := r.grantee.list(r.client, ctx, granteeID)
	if err != nil {
		return nil, err
	}
	for i := range grants {
		if grants[i].SecretID() == secretID {
			return &grants[i], nil
		}
	}
	return nil, nil
}

func (r *secretGrantResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan secretGrantModel
	resp.Diagnostics.Append(r.get(ctx, req.Plan, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	granteeID, secretID := plan.GranteeID.ValueString(), plan.SecretID.ValueString()

	existing, err := r.find(ctx, granteeID, secretID)
	if err != nil {
		resp.Diagnostics.AddError("Listing grants failed", err.Error())
		return
	}
	if existing != nil {
		resp.Diagnostics.AddError("Grant already exists",
			fmt.Sprintf("%s %s already holds %s as %s. Import it instead of creating it: terraform import <address> %s",
				r.grantee.noun, granteeID, secretID, existing.ID, existing.ID))
		return
	}

	g, err := r.grantee.grant(r.client, ctx, granteeID, secretID)
	if err != nil {
		resp.Diagnostics.AddError("Creating grant failed", err.Error())
		return
	}
	resp.Diagnostics.Append(r.set(ctx, &resp.State, g)...)
}

func (r *secretGrantResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state secretGrantModel
	resp.Diagnostics.Append(r.get(ctx, req.State, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.client.GetGrant(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading grant failed", err.Error())
		return
	}
	if r.grantee.idOf(g) == nil {
		resp.Diagnostics.AddError("Wrong grant type", fmt.Sprintf("Grant %s is not a %s grant.", g.ID, r.grantee.noun))
		return
	}
	resp.Diagnostics.Append(r.set(ctx, &resp.State, g)...)
}

func (r *secretGrantResource) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {
	// Every attribute requires replacement.
}

func (r *secretGrantResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state secretGrantModel
	resp.Diagnostics.Append(r.get(ctx, req.State, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteGrant(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting grant failed", err.Error())
	}
}

func (r *secretGrantResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := strings.TrimSpace(req.ID)
	if strings.HasPrefix(id, grantOIDPrefix) {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		return
	}
	granteeRef, secretRef, ok := strings.Cut(id, "/")
	if !ok || granteeRef == "" || secretRef == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected grant_... or <%s>/<secret>, each an OID or foreign_id; got %q.", r.grantee.noun, id))
		return
	}
	granteeID, err := r.grantee.resolve(ctx, r.client, granteeRef)
	if err != nil {
		resp.Diagnostics.AddError("Importing grant failed", err.Error())
		return
	}
	secretID, err := resolveStaticSecretID(ctx, r.client, secretRef)
	if err != nil {
		resp.Diagnostics.AddError("Importing grant failed", err.Error())
		return
	}
	g, err := r.find(ctx, granteeID, secretID)
	if err != nil {
		resp.Diagnostics.AddError("Importing grant failed", err.Error())
		return
	}
	if g == nil {
		resp.Diagnostics.AddError("Grant not found", fmt.Sprintf("%s %s holds no grant for %s.", r.grantee.noun, granteeID, secretID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), g.ID)...)
}
