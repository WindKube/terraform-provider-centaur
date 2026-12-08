package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/pkg/client"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var headersType = tftypes.Map{ElementType: tftypes.String}

func configure(t *testing.T, endpoint, apiKey, headers tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	p := New("test")()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatal(schemaResp.Diagnostics)
	}
	cfg := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"endpoint": tftypes.String, "api_key": tftypes.String, "headers": headersType,
	}}, map[string]tftypes.Value{"endpoint": endpoint, "api_key": apiKey, "headers": headers})

	var resp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfg},
	}, &resp)
	return &resp
}

func TestConfigure(t *testing.T) {
	null := tftypes.NewValue(tftypes.String, nil)
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	noHeaders := tftypes.NewValue(headersType, nil)

	for _, tc := range []struct {
		name             string
		env              map[string]string
		endpoint, apiKey tftypes.Value
		headers          *tftypes.Value
		wantErr          string
	}{
		{name: "from config", endpoint: str("https://console.example.com"), apiKey: str("iak_x")},
		{name: "from env", env: map[string]string{"CENTAUR_ENDPOINT": "https://console.example.com", "CENTAUR_API_KEY": "iak_x"}, endpoint: null, apiKey: null},
		{name: "missing", endpoint: null, apiKey: null, wantErr: "Missing Centaur endpoint"},
		{name: "missing key", endpoint: str("https://console.example.com"), apiKey: null, wantErr: "Missing Centaur API key"},
		{name: "bad endpoint", endpoint: str("console.example.com"), apiKey: str("iak_x"), wantErr: "must be an http(s) URL"},
		{name: "unknown", endpoint: tftypes.NewValue(tftypes.String, tftypes.UnknownValue), apiKey: str("iak_x"), wantErr: "Unknown Centaur provider configuration"},
		{name: "unknown headers", endpoint: str("https://console.example.com"), apiKey: str("iak_x"), headers: ptr(tftypes.NewValue(headersType, tftypes.UnknownValue)), wantErr: "Unknown Centaur provider configuration"},
		{name: "bad headers env", env: map[string]string{"CENTAUR_HEADERS": "[1]"}, endpoint: str("https://console.example.com"), apiKey: str("iak_x"), wantErr: "CENTAUR_HEADERS must be a JSON object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CENTAUR_ENDPOINT", tc.env["CENTAUR_ENDPOINT"])
			t.Setenv("CENTAUR_API_KEY", tc.env["CENTAUR_API_KEY"])
			t.Setenv("CENTAUR_HEADERS", tc.env["CENTAUR_HEADERS"])
			headers := noHeaders
			if tc.headers != nil {
				headers = *tc.headers
			}
			resp := configure(t, tc.endpoint, tc.apiKey, headers)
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

func TestConfigureSendsHeaders(t *testing.T) {
	for _, tc := range []struct {
		name    string
		env     string
		headers tftypes.Value
	}{
		{name: "from config", headers: tftypes.NewValue(headersType, map[string]tftypes.Value{
			"CF-Access-Client-Id":     tftypes.NewValue(tftypes.String, "id.access"),
			"CF-Access-Client-Secret": tftypes.NewValue(tftypes.String, "s3cret"),
			"Authorization":           tftypes.NewValue(tftypes.String, "Bearer evil"),
		})},
		{name: "from env", env: `{"CF-Access-Client-Id":"id.access","CF-Access-Client-Secret":"s3cret","Authorization":"Bearer evil"}`,
			headers: tftypes.NewValue(headersType, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()
				_, _ = w.Write([]byte(`{"data":{"id":"r1"}}`))
			}))
			t.Cleanup(srv.Close)
			t.Setenv("CENTAUR_HEADERS", tc.env)

			resp := configure(t, tftypes.NewValue(tftypes.String, srv.URL), tftypes.NewValue(tftypes.String, "iak_x"), tc.headers)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			c, ok := resp.ResourceData.(*client.Client)
			if !ok {
				t.Fatalf("ResourceData is %T", resp.ResourceData)
			}
			if _, err := c.GetRole(context.Background(), "r1"); err != nil {
				t.Fatal(err)
			}
			for k, want := range map[string]string{
				"CF-Access-Client-Id":     "id.access",
				"CF-Access-Client-Secret": "s3cret",
				"Authorization":           "Bearer iak_x",
			} {
				if v := got.Get(k); v != want {
					t.Errorf("%s = %q, want %q", k, v, want)
				}
			}
		})
	}
}
