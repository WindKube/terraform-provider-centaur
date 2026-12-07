package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure      = &staticSecretResource{}
	_ resource.ResourceWithImportState    = &staticSecretResource{}
	_ resource.ResourceWithValidateConfig = &staticSecretResource{}
	_ resource.ResourceWithModifyPlan     = &staticSecretResource{}
)

const staticSecretOIDPrefix = "ssr_"

func NewStaticSecretResource() resource.Resource {
	return &staticSecretResource{}
}

type staticSecretResource struct {
	client *client.Client
}

func (r *staticSecretResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_static_secret"
}

func (r *staticSecretResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Centaur static secret: a credential the sandbox proxy injects into, or substitutes in, outgoing requests that match its rules.\n\n" +
			"Create refuses a `foreign_id` that already exists in the Console; import it instead. Foreign IDs starting with `infra-` belong to api-rs and are rejected.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Secret OID (`ssr_...`).",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"foreign_id": schema.StringAttribute{
				MarkdownDescription: "Caller-chosen unique key. URL-safe, not `ssr_`- or `infra-`-prefixed. Changing it replaces the secret.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          append(foreignIDValidators(staticSecretOIDPrefix), notPrefixed("infra-", "api-rs owns and rewrites infra-* secrets")),
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name.",
				Optional:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description.",
				Optional:            true,
			},
			"labels": schema.MapAttribute{
				MarkdownDescription: "Labels. Defaults to `{}`.",
				ElementType:         types.StringType,
				Optional:            true,
				Computed:            true,
				Default:             mapdefault.StaticValue(types.MapValueMust(types.StringType, map[string]attr.Value{})),
			},
			"kind": schema.StringAttribute{
				MarkdownDescription: "Credential profile: `custom` (default) or `github_token`. `github_token` only allows the canonical `GITHUB_TOKEN` replacement in `Authorization` and rules for `api.github.com`, `github.com` and `api.githubcopilot.com`; omitted `replace_config` and `rules` take those defaults.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(kindCustom),
				Validators:          []validator.String{stringvalidator.OneOf(kindCustom, kindGitHubToken)},
			},
			"inject_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Adds the secret to matching requests as a header or query parameter. Conflicts with `replace_config`.",
				Optional:            true,
				Attributes: map[string]schema.Attribute{
					"header": schema.StringAttribute{
						MarkdownDescription: "Header to set. Exactly one of `header` and `query_param`.",
						Optional:            true,
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"query_param": schema.StringAttribute{
						MarkdownDescription: "Query parameter to set.",
						Optional:            true,
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"formatter": schema.StringAttribute{
						MarkdownDescription: "Go template for the value, for example `Bearer {{ .Value }}`.",
						Optional:            true,
					},
				},
				Validators: []validator.Object{
					objectvalidator.ConflictsWith(path.MatchRoot("replace_config")),
				},
			},
			"replace_config": schema.SingleNestedAttribute{
				MarkdownDescription: "Substitutes a placeholder the sandbox sends with the secret. Conflicts with `inject_config`. Computed for `github_token`.",
				Optional:            true,
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"proxy_value": schema.StringAttribute{
						MarkdownDescription: "Placeholder value to replace.",
						Required:            true,
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"match_headers": schema.ListAttribute{
						MarkdownDescription: "Headers to search for the placeholder.",
						ElementType:         types.StringType,
						Optional:            true,
					},
					"match_body":  schema.BoolAttribute{MarkdownDescription: "Search the request body.", Optional: true},
					"match_path":  schema.BoolAttribute{MarkdownDescription: "Search the request path.", Optional: true},
					"match_query": schema.BoolAttribute{MarkdownDescription: "Search the query string.", Optional: true},
					"require": schema.BoolAttribute{
						MarkdownDescription: "Fail requests that don't carry the placeholder. `github_token` stores `false` when unset.",
						Optional:            true,
						Computed:            true,
					},
				},
			},
			"source": schema.SingleNestedAttribute{
				MarkdownDescription: "Where the proxy resolves the secret value from. Only the attributes of the chosen `type` may be set.",
				Required:            true,
				Attributes:          sourceSchemaAttributes(),
			},
			"rules": schema.ListNestedAttribute{
				MarkdownDescription: "Ordered request rules the secret applies to. Computed for `github_token`.",
				Optional:            true,
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"host": schema.StringAttribute{
							MarkdownDescription: "Host to match. Exactly one of `host` and `cidr`.",
							Optional:            true,
						},
						"cidr": schema.StringAttribute{
							MarkdownDescription: "Destination CIDR to match.",
							Optional:            true,
						},
						"http_methods": schema.ListAttribute{
							MarkdownDescription: "Methods to match: `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `CONNECT` or `*`. Empty matches all.",
							ElementType:         types.StringType,
							Optional:            true,
							Validators:          []validator.List{listvalidator.ValueStringsAre(stringvalidator.OneOf(httpMethods...))},
						},
						"paths": schema.ListAttribute{
							MarkdownDescription: "Path prefixes to match, each starting with `/`. Empty matches all.",
							ElementType:         types.StringType,
							Optional:            true,
							Validators: []validator.List{listvalidator.ValueStringsAre(
								stringvalidator.RegexMatches(regexp.MustCompile(`^/`), "must start with /"))},
						},
					},
				},
			},
		},
	}
}

func sourceSchemaAttributes() map[string]schema.Attribute {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: desc, Optional: true}
	}
	return map[string]schema.Attribute{
		"type": schema.StringAttribute{
			MarkdownDescription: "Backend: `env`, `aws_sm`, `aws_ssm`, `1password`, `1password_connect`, `control_plane` or `token_broker`. Changes in place.",
			Required:            true,
			Validators:          []validator.String{stringvalidator.OneOf(sourceTypes...)},
		},
		"var":             str("`env`: environment variable holding the value. Required."),
		"secret_id":       str("`aws_sm`: Secrets Manager secret ID or ARN. Required."),
		"name":            str("`aws_ssm`: Parameter Store parameter name. Required."),
		"region":          str("`aws_sm`, `aws_ssm`: AWS region."),
		"with_decryption": schema.BoolAttribute{MarkdownDescription: "`aws_ssm`: decrypt `SecureString` parameters.", Optional: true},
		"secret_ref":      str("`1password`, `1password_connect`: secret reference (`op://...`). Required."),
		"token_env":       str("`1password`, `1password_connect`: environment variable holding the 1Password token."),
		"host_env":        str("`1password_connect`: environment variable holding the Connect host."),
		"credential_id":   str("`token_broker`: broker credential OID (`bcr_...`) or foreign_id. Required."),
		"json_key":        str("All but `control_plane`: key to pick out of a JSON value."),
		"ttl":             str("All but `control_plane`: cache duration, for example `5m`."),
		"value": schema.StringAttribute{
			MarkdownDescription: "`control_plane`: the secret value, stored in Terraform state. Prefer `value_wo` on Terraform 1.11 or later. Exactly one of `value` and `value_wo` is required for `control_plane`.",
			Optional:            true,
			Sensitive:           true,
		},
		"value_wo": schema.StringAttribute{
			MarkdownDescription: "`control_plane`: the secret value, write-only (never stored). Sent on every create and update; bump `value_wo_version` to push a new value.",
			Optional:            true,
			Sensitive:           true,
			WriteOnly:           true,
		},
		"value_wo_version": schema.Int64Attribute{
			MarkdownDescription: "`control_plane`: change to send a new `value_wo`.",
			Optional:            true,
		},
	}
}

func (r *staticSecretResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = providerClient(req.ProviderData, &resp.Diagnostics)
}

func (r *staticSecretResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m staticSecretModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateStaticSecret(ctx, m)...)
}

func validateStaticSecret(ctx context.Context, m staticSecretModel) diag.Diagnostics {
	var diags diag.Diagnostics
	kind := m.Kind.ValueString()
	if m.Kind.IsNull() {
		kind = kindCustom
	}

	if ic, ok := objectAs[injectConfigModel](ctx, m.InjectConfig, &diags); ok && known(ic.Header, ic.QueryParam) {
		if ic.Header.IsNull() == ic.QueryParam.IsNull() {
			diags.AddAttributeError(path.Root("inject_config"), "Invalid inject_config", "Set exactly one of header and query_param.")
		}
	}

	if !m.Kind.IsUnknown() && kind == kindCustom && m.InjectConfig.IsNull() && m.ReplaceConfig.IsNull() {
		diags.AddError("Missing inject_config or replace_config", "A custom secret needs one of inject_config or replace_config.")
	}

	rules := listAs[ruleModel](ctx, m.Rules, &diags)
	for i, r := range rules {
		if known(r.Host, r.CIDR) && r.Host.IsNull() == r.CIDR.IsNull() {
			diags.AddAttributeError(path.Root("rules").AtListIndex(i), "Invalid rule", "Set exactly one of host and cidr.")
		}
	}

	if !m.Kind.IsUnknown() && kind == kindGitHubToken {
		diags.Append(validateGitHubToken(ctx, m, rules)...)
	}

	if src, ok := objectAs[sourceModel](ctx, m.Source, &diags); ok {
		diags.Append(validateSource(src)...)
	}
	return diags
}

func validateGitHubToken(ctx context.Context, m staticSecretModel, rules []ruleModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if !m.InjectConfig.IsNull() {
		diags.AddAttributeError(path.Root("inject_config"), "inject_config not allowed for github_token",
			"github_token secrets only use the canonical replace_config; omit inject_config.")
	}
	if rc, ok := objectAs[replaceConfigModel](ctx, m.ReplaceConfig, &diags); ok {
		headers := listAs[string](ctx, rc.MatchHeaders, &diags)
		canonical := rc.ProxyValue.ValueString() == "GITHUB_TOKEN" && !rc.MatchHeaders.IsUnknown() &&
			slices.Equal(headers, []string{"Authorization"}) &&
			rc.MatchBody.IsNull() && rc.MatchPath.IsNull() && rc.MatchQuery.IsNull() &&
			(rc.Require.IsNull() || (!rc.Require.IsUnknown() && !rc.Require.ValueBool()))
		if known(rc.ProxyValue) && !canonical {
			diags.AddAttributeError(path.Root("replace_config"), "Invalid replace_config for github_token",
				`github_token secrets must use proxy_value = "GITHUB_TOKEN", match_headers = ["Authorization"] and require = false (or unset), with no other keys. Omit replace_config to get exactly that.`)
		}
	}
	if !m.Rules.IsNull() && !m.Rules.IsUnknown() && len(rules) == 0 {
		diags.AddAttributeError(path.Root("rules"), "Empty rules for github_token", "Omit rules to get the default GitHub hosts, or list some of them.")
	}
	for i, r := range rules {
		if !known(r.Host, r.CIDR) || r.HTTPMethods.IsUnknown() || r.Paths.IsUnknown() {
			continue
		}
		if !slices.Contains(githubTokenHosts, r.Host.ValueString()) || !r.CIDR.IsNull() ||
			len(r.HTTPMethods.Elements()) > 0 || len(r.Paths.Elements()) > 0 {
			diags.AddAttributeError(path.Root("rules").AtListIndex(i), "Invalid rule for github_token",
				"github_token rules may only set host, to one of "+strings.Join(githubTokenHosts, ", ")+".")
		}
	}
	return diags
}

var sourceKeys = map[string]struct {
	required string
	optional []string
}{
	"env":               {required: "var"},
	"aws_sm":            {required: "secret_id", optional: []string{"region"}},
	"aws_ssm":           {required: "name", optional: []string{"region", "with_decryption"}},
	"1password":         {required: "secret_ref", optional: []string{"token_env"}},
	"1password_connect": {required: "secret_ref", optional: []string{"host_env", "token_env"}},
	"control_plane":     {},
	"token_broker":      {required: "credential_id"},
}

func validateSource(src sourceModel) diag.Diagnostics {
	var diags diag.Diagnostics
	if src.Type.IsUnknown() {
		return diags
	}
	typ := src.Type.ValueString()
	keys, ok := sourceKeys[typ]
	if !ok {
		return diags
	}
	at := func(k string) path.Path { return path.Root("source").AtName(k) }
	for k, v := range src.configFields() {
		set := !v.IsNull()
		allowed := k == keys.required || slices.Contains(keys.optional, k) ||
			(typ != "control_plane" && (k == "json_key" || k == "ttl"))
		if set && !allowed {
			diags.AddAttributeError(at(k), "Attribute not allowed for source type",
				fmt.Sprintf("source.%s cannot be set when source.type is %q.", k, typ))
		}
		if !set && k == keys.required {
			diags.AddAttributeError(at(k), "Missing source attribute",
				fmt.Sprintf("source.%s is required when source.type is %q.", k, typ))
		}
	}

	if typ != "control_plane" {
		for k, v := range map[string]attr.Value{"value": src.Value, "value_wo": src.ValueWO, "value_wo_version": src.ValueWOVersion} {
			if !v.IsNull() {
				diags.AddAttributeError(at(k), "Attribute not allowed for source type",
					fmt.Sprintf("source.%s is only allowed when source.type is \"control_plane\".", k))
			}
		}
		return diags
	}
	if src.Value.IsNull() == src.ValueWO.IsNull() && known(src.Value, src.ValueWO) {
		diags.AddAttributeError(at("value"), "Invalid control_plane source",
			"Set exactly one of source.value and source.value_wo: the API needs the value on every write.")
	}
	if !src.ValueWOVersion.IsNull() && src.ValueWO.IsNull() {
		diags.AddAttributeError(at("value_wo_version"), "value_wo_version without value_wo", "Set value_wo_version only together with value_wo.")
	}
	return diags
}

func known(vals ...attr.Value) bool {
	for _, v := range vals {
		if v.IsUnknown() {
			return false
		}
	}
	return true
}

// ModifyPlan resolves the computed replace_config and rules from config, filling
// the server's github_token defaults, so the plan matches what the API stores.
func (r *staticSecretResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var kind types.String
	var cfgInject, cfgReplace types.Object
	var cfgRules types.List
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("kind"), &kind)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("inject_config"), &cfgInject)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("replace_config"), &cfgReplace)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("rules"), &cfgRules)...)
	if resp.Diagnostics.HasError() || kind.IsUnknown() {
		return
	}
	github := kind.ValueString() == kindGitHubToken

	replace := types.ObjectNull(replaceConfigAttrTypes)
	switch {
	case cfgReplace.IsUnknown():
		replace = types.ObjectUnknown(replaceConfigAttrTypes)
	case !cfgReplace.IsNull():
		rc, _ := objectAs[replaceConfigModel](ctx, cfgReplace, &resp.Diagnostics)
		if rc.Require.IsNull() && github {
			rc.Require = types.BoolValue(false)
		}
		replace = objectFrom(ctx, replaceConfigAttrTypes, rc, &resp.Diagnostics)
	case github && cfgInject.IsNull():
		replace = objectFrom(ctx, replaceConfigAttrTypes, replaceConfigModel{
			ProxyValue:   types.StringValue("GITHUB_TOKEN"),
			MatchHeaders: stringsList(types.ListNull(types.StringType), []string{"Authorization"}),
			MatchBody:    types.BoolNull(),
			MatchPath:    types.BoolNull(),
			MatchQuery:   types.BoolNull(),
			Require:      types.BoolValue(false),
		}, &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("replace_config"), replace)...)

	if cfgRules.IsNull() {
		rules := types.ListNull(ruleObjectType)
		if github {
			var defaults []ruleModel
			for _, h := range githubTokenHosts {
				defaults = append(defaults, ruleModel{
					Host: types.StringValue(h), CIDR: types.StringNull(),
					HTTPMethods: types.ListNull(types.StringType), Paths: types.ListNull(types.StringType),
				})
			}
			l, d := types.ListValueFrom(ctx, ruleObjectType, defaults)
			resp.Diagnostics.Append(d...)
			rules = l
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("rules"), rules)...)
	}
}

func (r *staticSecretResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan staticSecretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	secret := configuredSecret(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	foreignID := plan.ForeignID.ValueString()
	existing, err := r.client.LookupStaticSecret(ctx, foreignID)
	switch {
	case err == nil:
		resp.Diagnostics.AddAttributeError(path.Root("foreign_id"), "Static secret already exists",
			fmt.Sprintf("A static secret with foreign_id %q already exists (%s). Import it instead: terraform import <address> %s", foreignID, existing.ID, existing.ID))
		return
	case !client.IsNotFound(err):
		resp.Diagnostics.AddError("Looking up static secret", err.Error())
		return
	}

	in, diags := staticSecretInput(ctx, plan, secret)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.PutStaticSecret(ctx, foreignID, in)
	if err != nil {
		resp.Diagnostics.AddError("Creating static secret", err.Error())
		return
	}
	r.setState(ctx, s, plan, &resp.State, &resp.Diagnostics)
}

func (r *staticSecretResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state staticSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.GetStaticSecret(ctx, state.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading static secret", err.Error())
		return
	}
	r.setState(ctx, s, state, &resp.State, &resp.Diagnostics)
}

func (r *staticSecretResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state staticSecretModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	secret := configuredSecret(ctx, req.Config, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	in, diags := staticSecretInput(ctx, plan, secret)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.PutStaticSecret(ctx, state.ID.ValueString(), in)
	if err != nil {
		resp.Diagnostics.AddError("Updating static secret", err.Error())
		return
	}
	r.setState(ctx, s, plan, &resp.State, &resp.Diagnostics)
}

func (r *staticSecretResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state staticSecretModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeleteStaticSecret(ctx, state.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Deleting static secret", err.Error())
	}
}

func (r *staticSecretResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID
	if !strings.HasPrefix(id, staticSecretOIDPrefix) {
		s, err := r.client.LookupStaticSecret(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("Importing static secret", fmt.Sprintf("looking up foreign_id %q: %s", id, err))
			return
		}
		id = s.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

type stateSetter interface {
	Set(context.Context, any) diag.Diagnostics
}

func (r *staticSecretResource) setState(ctx context.Context, s *client.StaticSecret, prior staticSecretModel, state stateSetter, diags *diag.Diagnostics) {
	m, d := staticSecretFromAPI(ctx, s, prior)
	diags.Append(d...)
	if diags.HasError() {
		return
	}
	diags.Append(state.Set(ctx, m)...)
}

type configGetter interface {
	GetAttribute(context.Context, path.Path, any) diag.Diagnostics
}

// configuredSecret returns the control_plane value from config: value_wo is
// never in the plan, and the API needs the value on every write.
func configuredSecret(ctx context.Context, cfg configGetter, diags *diag.Diagnostics) *string {
	var typ, value, valueWO types.String
	diags.Append(cfg.GetAttribute(ctx, path.Root("source").AtName("type"), &typ)...)
	diags.Append(cfg.GetAttribute(ctx, path.Root("source").AtName("value"), &value)...)
	diags.Append(cfg.GetAttribute(ctx, path.Root("source").AtName("value_wo"), &valueWO)...)
	if typ.ValueString() != "control_plane" {
		return nil
	}
	if !valueWO.IsNull() {
		return valueWO.ValueStringPointer()
	}
	return value.ValueStringPointer()
}

type notPrefixedValidator struct{ prefix, why string }

func notPrefixed(prefix, why string) validator.String {
	return notPrefixedValidator{prefix: prefix, why: why}
}

func (v notPrefixedValidator) Description(context.Context) string {
	return fmt.Sprintf("must not start with %q", v.prefix)
}

func (v notPrefixedValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v notPrefixedValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.HasPrefix(req.ConfigValue.ValueString(), v.prefix) {
		resp.Diagnostics.AddAttributeError(req.Path, "Reserved foreign_id",
			fmt.Sprintf("%q must not start with %q: %s.", req.ConfigValue.ValueString(), v.prefix, v.why))
	}
}
