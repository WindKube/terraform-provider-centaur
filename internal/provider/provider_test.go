package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func configure(t *testing.T, endpoint, apiKey tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	p := New("test")()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatal(schemaResp.Diagnostics)
	}
	cfg := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"endpoint": tftypes.String, "api_key": tftypes.String,
	}}, map[string]tftypes.Value{"endpoint": endpoint, "api_key": apiKey})

	var resp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfg},
	}, &resp)
	return &resp
}

func TestConfigure(t *testing.T) {
	null := tftypes.NewValue(tftypes.String, nil)
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }

	for _, tc := range []struct {
		name             string
		env              map[string]string
		endpoint, apiKey tftypes.Value
		wantErr          string
	}{
		{name: "from config", endpoint: str("https://console.example.com"), apiKey: str("iak_x")},
		{name: "from env", env: map[string]string{"CENTAUR_ENDPOINT": "https://console.example.com", "CENTAUR_API_KEY": "iak_x"}, endpoint: null, apiKey: null},
		{name: "missing", endpoint: null, apiKey: null, wantErr: "Missing Centaur endpoint"},
		{name: "missing key", endpoint: str("https://console.example.com"), apiKey: null, wantErr: "Missing Centaur API key"},
		{name: "bad endpoint", endpoint: str("console.example.com"), apiKey: str("iak_x"), wantErr: "must be an http(s) URL"},
		{name: "unknown", endpoint: tftypes.NewValue(tftypes.String, tftypes.UnknownValue), apiKey: str("iak_x"), wantErr: "Unknown Centaur provider configuration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CENTAUR_ENDPOINT", tc.env["CENTAUR_ENDPOINT"])
			t.Setenv("CENTAUR_API_KEY", tc.env["CENTAUR_API_KEY"])
			resp := configure(t, tc.endpoint, tc.apiKey)
			if tc.wantErr == "" {
				if resp.Diagnostics.HasError() {
					t.Fatal(resp.Diagnostics)
				}
				if resp.ResourceData == nil || resp.DataSourceData == nil {
					t.Fatal("client was not set")
				}
				return
			}
			var msgs []string
			for _, d := range resp.Diagnostics.Errors() {
				msgs = append(msgs, d.Summary()+": "+d.Detail())
			}
			if !strings.Contains(strings.Join(msgs, "\n"), tc.wantErr) {
				t.Fatalf("diagnostics %q do not mention %q", msgs, tc.wantErr)
			}
		})
	}
}
