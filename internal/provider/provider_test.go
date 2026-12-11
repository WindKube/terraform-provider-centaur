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

var (
	headersType = tftypes.Map{ElementType: tftypes.String}
	httpType    = tftypes.Object{AttributeTypes: map[string]tftypes.Type{"headers": headersType, "host": tftypes.String}}
)

func httpValue(headers map[string]tftypes.Value, host tftypes.Value) tftypes.Value {
	h := tftypes.NewValue(headersType, nil)
	if headers != nil {
		h = tftypes.NewValue(headersType, headers)
	}
	return tftypes.NewValue(httpType, map[string]tftypes.Value{"headers": h, "host": host})
}

func configure(t *testing.T, endpoint, apiKey, httpCfg tftypes.Value) *provider.ConfigureResponse {
	t.Helper()
	p := New("test")()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)
	if schemaResp.Diagnostics.HasError() {
		t.Fatal(schemaResp.Diagnostics)
	}
	cfg := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		"endpoint": tftypes.String, "api_key": tftypes.String, "http": httpType,
	}}, map[string]tftypes.Value{"endpoint": endpoint, "api_key": apiKey, "http": httpCfg})

	var resp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: cfg},
	}, &resp)
	return &resp
}

func TestConfigure(t *testing.T) {
	null := tftypes.NewValue(tftypes.String, nil)
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	noHTTP := tftypes.NewValue(httpType, nil)

	for _, tc := range []struct {
		name             string
		env              map[string]string
		endpoint, apiKey tftypes.Value
		http             *tftypes.Value
		wantErr          string
	}{
		{name: "from config", endpoint: str("https://console.example.com"), apiKey: str("iak_x")},
		{name: "from env", env: map[string]string{"CENTAUR_ENDPOINT": "https://console.example.com", "CENTAUR_API_KEY": "iak_x"}, endpoint: null, apiKey: null},
		{name: "missing", endpoint: null, apiKey: null, wantErr: "Missing Centaur endpoint"},
		{name: "missing key", endpoint: str("https://console.example.com"), apiKey: null, wantErr: "Missing Centaur API key"},
		{name: "bad endpoint", endpoint: str("console.example.com"), apiKey: str("iak_x"), wantErr: "must be an http(s) URL"},
		{name: "unknown", endpoint: tftypes.NewValue(tftypes.String, tftypes.UnknownValue), apiKey: str("iak_x"), wantErr: "Unknown Centaur provider configuration"},
		{name: "unknown http", endpoint: str("https://console.example.com"), apiKey: str("iak_x"), http: ptr(tftypes.NewValue(httpType, tftypes.UnknownValue)), wantErr: "Unknown Centaur provider configuration"},
		{name: "unknown headers", endpoint: str("https://console.example.com"), apiKey: str("iak_x"), http: ptr(tftypes.NewValue(httpType, map[string]tftypes.Value{
			"headers": tftypes.NewValue(headersType, tftypes.UnknownValue), "host": null,
		})), wantErr: "Unknown Centaur provider configuration"},
		{name: "unknown host", endpoint: str("https://console.example.com"), apiKey: str("iak_x"), http: ptr(httpValue(nil, tftypes.NewValue(tftypes.String, tftypes.UnknownValue))), wantErr: "Unknown Centaur provider configuration"},
		{name: "host in headers", endpoint: str("https://console.example.com"), apiKey: str("iak_x"), http: ptr(httpValue(map[string]tftypes.Value{"host": str("console.example.com")}, null)), wantErr: "Set http.host"},
		{name: "host in headers env", env: map[string]string{"CENTAUR_HEADERS": `{"Host":"console.example.com"}`}, endpoint: str("https://console.example.com"), apiKey: str("iak_x"), wantErr: "Set http.host"},
		{name: "bad host", endpoint: str("https://console.example.com"), apiKey: str("iak_x"), http: ptr(httpValue(nil, str("https://console.example.com"))), wantErr: "must be a host name"},
		{name: "bad headers env", env: map[string]string{"CENTAUR_HEADERS": "[1]"}, endpoint: str("https://console.example.com"), apiKey: str("iak_x"), wantErr: "CENTAUR_HEADERS must be a JSON object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CENTAUR_ENDPOINT", tc.env["CENTAUR_ENDPOINT"])
			t.Setenv("CENTAUR_API_KEY", tc.env["CENTAUR_API_KEY"])
			t.Setenv("CENTAUR_HEADERS", tc.env["CENTAUR_HEADERS"])
			t.Setenv("CENTAUR_HOST_HEADER", "")
			httpCfg := noHTTP
			if tc.http != nil {
				httpCfg = *tc.http
			}
			resp := configure(t, tc.endpoint, tc.apiKey, httpCfg)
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
		name string
		env  string
		http tftypes.Value
	}{
		{name: "from config", http: httpValue(map[string]tftypes.Value{
			"CF-Access-Client-Id":     tftypes.NewValue(tftypes.String, "id.access"),
			"CF-Access-Client-Secret": tftypes.NewValue(tftypes.String, "s3cret"),
			"Authorization":           tftypes.NewValue(tftypes.String, "Bearer evil"),
		}, tftypes.NewValue(tftypes.String, nil))},
		{name: "from env", env: `{"CF-Access-Client-Id":"id.access","CF-Access-Client-Secret":"s3cret","Authorization":"Bearer evil"}`,
			http: tftypes.NewValue(httpType, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got http.Header
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Header.Clone()
				_, _ = w.Write([]byte(`{"data":{"id":"r1"}}`))
			}))
			t.Cleanup(srv.Close)
			t.Setenv("CENTAUR_HEADERS", tc.env)

			resp := configure(t, tftypes.NewValue(tftypes.String, srv.URL), tftypes.NewValue(tftypes.String, "iak_x"), tc.http)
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

func TestConfigureSendsHost(t *testing.T) {
	null := tftypes.NewValue(tftypes.String, nil)
	for _, tc := range []struct {
		name string
		env  string
		http tftypes.Value
		want string
	}{
		{name: "from config", http: httpValue(nil, tftypes.NewValue(tftypes.String, "console.example.com")), want: "console.example.com"},
		{name: "config wins over env", env: "other.example.com", http: httpValue(nil, tftypes.NewValue(tftypes.String, "console.example.com:8443")), want: "console.example.com:8443"},
		{name: "from env", env: "console.example.com", http: tftypes.NewValue(httpType, nil), want: "console.example.com"},
		{name: "from env with http block", env: "console.example.com", http: httpValue(nil, null), want: "console.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got = r.Host
				_, _ = w.Write([]byte(`{"data":{"id":"r1"}}`))
			}))
			t.Cleanup(srv.Close)
			t.Setenv("CENTAUR_HEADERS", "")
			t.Setenv("CENTAUR_HOST_HEADER", tc.env)

			resp := configure(t, tftypes.NewValue(tftypes.String, srv.URL), tftypes.NewValue(tftypes.String, "iak_x"), tc.http)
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
			if got != tc.want {
				t.Errorf("Host = %q, want %q", got, tc.want)
			}
		})
	}
}
