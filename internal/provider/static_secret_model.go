package provider

import (
	"context"
	"strconv"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

const (
	kindCustom      = "custom"
	kindGitHubToken = "github_token"
)

var (
	githubTokenHosts = []string{"api.github.com", "github.com", "api.githubcopilot.com"}
	httpMethods      = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "*"}
	sourceTypes      = []string{"env", "aws_sm", "aws_ssm", "1password", "1password_connect", "control_plane", "token_broker"}
)

type staticSecretModel struct {
	ID            types.String `tfsdk:"id"`
	ForeignID     types.String `tfsdk:"foreign_id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Labels        types.Map    `tfsdk:"labels"`
	Kind          types.String `tfsdk:"kind"`
	InjectConfig  types.Object `tfsdk:"inject_config"`
	ReplaceConfig types.Object `tfsdk:"replace_config"`
	Source        types.Object `tfsdk:"source"`
	Rules         types.List   `tfsdk:"rules"`
}

type injectConfigModel struct {
	Header     types.String `tfsdk:"header"`
	QueryParam types.String `tfsdk:"query_param"`
	Formatter  types.String `tfsdk:"formatter"`
}

type replaceConfigModel struct {
	ProxyValue   types.String `tfsdk:"proxy_value"`
	MatchHeaders types.List   `tfsdk:"match_headers"`
	MatchBody    types.Bool   `tfsdk:"match_body"`
	MatchPath    types.Bool   `tfsdk:"match_path"`
	MatchQuery   types.Bool   `tfsdk:"match_query"`
	Require      types.Bool   `tfsdk:"require"`
}

type ruleModel struct {
	Host        types.String `tfsdk:"host"`
	CIDR        types.String `tfsdk:"cidr"`
	HTTPMethods types.List   `tfsdk:"http_methods"`
	Paths       types.List   `tfsdk:"paths"`
}

// sourceConfigModel is what the API stores and returns for a source.
type sourceConfigModel struct {
	Type           types.String `tfsdk:"type"`
	Var            types.String `tfsdk:"var"`
	SecretID       types.String `tfsdk:"secret_id"`
	Name           types.String `tfsdk:"name"`
	Region         types.String `tfsdk:"region"`
	WithDecryption types.Bool   `tfsdk:"with_decryption"`
	SecretRef      types.String `tfsdk:"secret_ref"`
	TokenEnv       types.String `tfsdk:"token_env"`
	HostEnv        types.String `tfsdk:"host_env"`
	CredentialID   types.String `tfsdk:"credential_id"`
	JSONKey        types.String `tfsdk:"json_key"`
	TTL            types.String `tfsdk:"ttl"`
}

type sourceModel struct {
	sourceConfigModel
	Value          types.String `tfsdk:"value"`
	ValueWO        types.String `tfsdk:"value_wo"`
	ValueWOVersion types.Int64  `tfsdk:"value_wo_version"`
}

var (
	stringList = types.ListType{ElemType: types.StringType}

	injectConfigAttrTypes = map[string]attr.Type{
		"header": types.StringType, "query_param": types.StringType, "formatter": types.StringType,
	}
	replaceConfigAttrTypes = map[string]attr.Type{
		"proxy_value": types.StringType, "match_headers": stringList,
		"match_body": types.BoolType, "match_path": types.BoolType, "match_query": types.BoolType, "require": types.BoolType,
	}
	ruleAttrTypes = map[string]attr.Type{
		"host": types.StringType, "cidr": types.StringType, "http_methods": stringList, "paths": stringList,
	}
	sourceConfigAttrTypes = map[string]attr.Type{
		"type": types.StringType, "var": types.StringType, "secret_id": types.StringType, "name": types.StringType,
		"region": types.StringType, "with_decryption": types.BoolType, "secret_ref": types.StringType,
		"token_env": types.StringType, "host_env": types.StringType, "credential_id": types.StringType,
		"json_key": types.StringType, "ttl": types.StringType,
	}
	sourceAttrTypes = func() map[string]attr.Type {
		m := map[string]attr.Type{"value": types.StringType, "value_wo": types.StringType, "value_wo_version": types.Int64Type}
		for k, v := range sourceConfigAttrTypes {
			m[k] = v
		}
		return m
	}()
	ruleObjectType = types.ObjectType{AttrTypes: ruleAttrTypes}
)

// configFields maps each source config key to its value, without type.
func (s sourceConfigModel) configFields() map[string]attr.Value {
	return map[string]attr.Value{
		"var": s.Var, "secret_id": s.SecretID, "name": s.Name, "region": s.Region,
		"with_decryption": s.WithDecryption, "secret_ref": s.SecretRef, "token_env": s.TokenEnv,
		"host_env": s.HostEnv, "credential_id": s.CredentialID, "json_key": s.JSONKey, "ttl": s.TTL,
	}
}

func objectAs[T any](ctx context.Context, o types.Object, diags *diag.Diagnostics) (T, bool) {
	var out T
	if o.IsNull() || o.IsUnknown() {
		return out, false
	}
	diags.Append(o.As(ctx, &out, basetypes.ObjectAsOptions{})...)
	return out, !diags.HasError()
}

func listAs[T any](ctx context.Context, l types.List, diags *diag.Diagnostics) []T {
	var out []T
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	diags.Append(l.ElementsAs(ctx, &out, false)...)
	return out
}

func staticSecretInput(ctx context.Context, m staticSecretModel, secret *string) (client.StaticSecretInput, diag.Diagnostics) {
	var diags diag.Diagnostics
	in := client.StaticSecretInput{
		ForeignID:   m.ForeignID.ValueString(),
		Name:        m.Name.ValueStringPointer(),
		Description: m.Description.ValueStringPointer(),
		Labels:      client.Labels{},
		Kind:        m.Kind.ValueString(),
		Rules:       []client.RequestRule{},
	}
	if !m.Labels.IsNull() && !m.Labels.IsUnknown() {
		diags.Append(m.Labels.ElementsAs(ctx, (*map[string]string)(&in.Labels), false)...)
	}
	if ic, ok := objectAs[injectConfigModel](ctx, m.InjectConfig, &diags); ok {
		in.InjectConfig = &client.InjectConfig{
			Header:     ic.Header.ValueStringPointer(),
			QueryParam: ic.QueryParam.ValueStringPointer(),
			Formatter:  ic.Formatter.ValueStringPointer(),
		}
	}
	if rc, ok := objectAs[replaceConfigModel](ctx, m.ReplaceConfig, &diags); ok {
		in.ReplaceConfig = &client.ReplaceConfig{
			ProxyValue:   rc.ProxyValue.ValueString(),
			MatchHeaders: listAs[string](ctx, rc.MatchHeaders, &diags),
			MatchBody:    rc.MatchBody.ValueBoolPointer(),
			MatchPath:    rc.MatchPath.ValueBoolPointer(),
			MatchQuery:   rc.MatchQuery.ValueBoolPointer(),
			Require:      rc.Require.ValueBoolPointer(),
		}
	}
	if src, ok := objectAs[sourceModel](ctx, m.Source, &diags); ok {
		cfg := map[string]any{}
		for k, v := range src.configFields() {
			switch v := v.(type) {
			case types.String:
				if !v.IsNull() {
					cfg[k] = v.ValueString()
				}
			case types.Bool:
				if !v.IsNull() {
					cfg[k] = v.ValueBool()
				}
			}
		}
		in.Source = &client.SecretSource{SourceType: src.Type.ValueString(), Config: cfg, Secret: secret}
	}
	for _, r := range listAs[ruleModel](ctx, m.Rules, &diags) {
		in.Rules = append(in.Rules, client.RequestRule{
			Host:        r.Host.ValueStringPointer(),
			CIDR:        r.CIDR.ValueStringPointer(),
			HTTPMethods: listAs[string](ctx, r.HTTPMethods, &diags),
			Paths:       listAs[string](ctx, r.Paths, &diags),
		})
	}
	return in, diags
}

// staticSecretFromAPI maps a secret onto the model. prior is the plan or state:
// it keeps empty lists apart from null ones and carries the source's value
// fields, which the API never returns.
func staticSecretFromAPI(ctx context.Context, s *client.StaticSecret, prior staticSecretModel) (staticSecretModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := staticSecretModel{
		ID:          types.StringValue(s.ID),
		ForeignID:   types.StringPointerValue(s.ForeignID),
		Name:        types.StringPointerValue(s.Name),
		Description: types.StringPointerValue(s.Description),
		Kind:        types.StringValue(s.Kind),
	}

	labels, d := types.MapValueFrom(ctx, types.StringType, map[string]string(s.Labels))
	diags.Append(d...)
	if s.Labels == nil {
		labels = types.MapValueMust(types.StringType, map[string]attr.Value{})
	}
	m.Labels = labels

	m.InjectConfig = types.ObjectNull(injectConfigAttrTypes)
	if ic := s.InjectConfig; ic != nil {
		m.InjectConfig = objectFrom(ctx, injectConfigAttrTypes, injectConfigModel{
			Header:     types.StringPointerValue(ic.Header),
			QueryParam: types.StringPointerValue(ic.QueryParam),
			Formatter:  types.StringPointerValue(ic.Formatter),
		}, &diags)
	}

	m.ReplaceConfig = types.ObjectNull(replaceConfigAttrTypes)
	if rc := s.ReplaceConfig; rc != nil {
		priorRC, _ := objectAs[replaceConfigModel](ctx, prior.ReplaceConfig, &diags)
		m.ReplaceConfig = objectFrom(ctx, replaceConfigAttrTypes, replaceConfigModel{
			ProxyValue:   types.StringValue(rc.ProxyValue),
			MatchHeaders: stringsList(priorRC.MatchHeaders, rc.MatchHeaders),
			MatchBody:    types.BoolPointerValue(rc.MatchBody),
			MatchPath:    types.BoolPointerValue(rc.MatchPath),
			MatchQuery:   types.BoolPointerValue(rc.MatchQuery),
			Require:      types.BoolPointerValue(rc.Require),
		}, &diags)
	}

	m.Source = types.ObjectNull(sourceAttrTypes)
	if src := s.Source; src != nil {
		priorSrc, _ := objectAs[sourceModel](ctx, prior.Source, &diags)
		m.Source = objectFrom(ctx, sourceAttrTypes, sourceModel{
			sourceConfigModel: sourceConfigFromAPI(src),
			Value:             priorSrc.Value,
			ValueWO:           types.StringNull(),
			ValueWOVersion:    priorSrc.ValueWOVersion,
		}, &diags)
	}

	priorRules := listAs[ruleModel](ctx, prior.Rules, &diags)
	if len(s.Rules) == 0 {
		m.Rules = types.ListNull(ruleObjectType)
		if !prior.Rules.IsNull() && !prior.Rules.IsUnknown() {
			m.Rules = types.ListValueMust(ruleObjectType, []attr.Value{})
		}
	} else {
		rules := make([]ruleModel, len(s.Rules))
		for i, r := range s.Rules {
			var p ruleModel
			if i < len(priorRules) {
				p = priorRules[i]
			}
			rules[i] = ruleModel{
				Host:        types.StringPointerValue(r.Host),
				CIDR:        types.StringPointerValue(r.CIDR),
				HTTPMethods: stringsList(p.HTTPMethods, r.HTTPMethods),
				Paths:       stringsList(p.Paths, r.Paths),
			}
		}
		l, d := types.ListValueFrom(ctx, ruleObjectType, rules)
		diags.Append(d...)
		m.Rules = l
	}
	return m, diags
}

func sourceConfigFromAPI(src *client.SecretSource) sourceConfigModel {
	c := src.Config
	return sourceConfigModel{
		Type:           types.StringValue(src.SourceType),
		Var:            configString(c, "var"),
		SecretID:       configString(c, "secret_id"),
		Name:           configString(c, "name"),
		Region:         configString(c, "region"),
		WithDecryption: configBool(c, "with_decryption"),
		SecretRef:      configString(c, "secret_ref"),
		TokenEnv:       configString(c, "token_env"),
		HostEnv:        configString(c, "host_env"),
		CredentialID:   configString(c, "credential_id"),
		JSONKey:        configString(c, "json_key"),
		TTL:            configString(c, "ttl"),
	}
}

func configString(c map[string]any, key string) types.String {
	switch v := c[key].(type) {
	case nil:
		return types.StringNull()
	case string:
		return types.StringValue(v)
	case bool:
		return types.StringValue(strconv.FormatBool(v))
	case float64:
		return types.StringValue(strconv.FormatFloat(v, 'f', -1, 64))
	default:
		return types.StringNull()
	}
}

func configBool(c map[string]any, key string) types.Bool {
	switch v := c[key].(type) {
	case bool:
		return types.BoolValue(v)
	case string:
		if b, err := strconv.ParseBool(v); err == nil {
			return types.BoolValue(b)
		}
	}
	return types.BoolNull()
}

// stringsList keeps an empty list empty and a null one null, as prior had it;
// the API returns [] for both.
func stringsList(prior types.List, vals []string) types.List {
	if len(vals) == 0 {
		if prior.IsNull() || prior.IsUnknown() {
			return types.ListNull(types.StringType)
		}
		return types.ListValueMust(types.StringType, []attr.Value{})
	}
	elems := make([]attr.Value, len(vals))
	for i, v := range vals {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

func objectFrom(ctx context.Context, attrTypes map[string]attr.Type, v any, diags *diag.Diagnostics) types.Object {
	o, d := types.ObjectValueFrom(ctx, attrTypes, v)
	diags.Append(d...)
	return o
}
