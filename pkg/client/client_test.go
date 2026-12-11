package client

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type call struct {
	method, path, query string
	body                map[string]any
}

// fakeConsole answers each request with the next response and records the calls.
func fakeConsole(t *testing.T, responses ...func(w http.ResponseWriter)) (*Client, *[]call) {
	t.Helper()
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer iak_test" {
			t.Errorf("Authorization = %q", got)
		}
		c := call{method: r.Method, path: r.URL.EscapedPath(), query: r.URL.RawQuery}
		if b, _ := io.ReadAll(r.Body); len(b) > 0 {
			var env struct {
				Data map[string]any `json:"data"`
			}
			if err := json.Unmarshal(b, &env); err != nil || env.Data == nil {
				t.Errorf("body %s is not a data envelope", b)
			}
			c.body = env.Data
		}
		calls = append(calls, c)
		if len(calls) > len(responses) {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
		}
		responses[len(calls)-1](w)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/", "iak_test")
	if err != nil {
		t.Fatal(err)
	}
	return c, &calls
}

func respond(status int, body string) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func ptr[T any](v T) *T { return &v }

func assertCall(t *testing.T, got call, method, path string) {
	t.Helper()
	if got.method != method || got.path != path {
		t.Fatalf("request = %s %s, want %s %s", got.method, got.path, method, path)
	}
}

func TestNewRejectsBadConfig(t *testing.T) {
	for _, tc := range []struct{ endpoint, key, host string }{
		{"console.example.com", "iak_x", ""},
		{"ftp://console.example.com", "iak_x", ""},
		{"https://console.example.com", "", ""},
		{"https://console.example.com", "iak_x", "https://console.example.com"},
		{"https://console.example.com", "iak_x", "console.example.com/api"},
	} {
		if _, err := New(tc.endpoint, tc.key, WithHost(tc.host)); err == nil {
			t.Errorf("New(%q, %q, WithHost(%q)) succeeded", tc.endpoint, tc.key, tc.host)
		}
	}
}

func TestPutStaticSecretSendsFullDocument(t *testing.T) {
	c, calls := fakeConsole(t, respond(201, `{"data": {
		"id": "ssr_1", "foreign_id": "github/token", "name": "GitHub", "description": null,
		"labels": {"team": "infra", "tier": 1, "on": true}, "kind": "github_token",
		"inject_config": null,
		"replace_config": {"proxy_value": "GITHUB_TOKEN", "match_headers": ["Authorization"], "require": false},
		"source": {"source_type": "env", "config": {"var": "GITHUB_TOKEN"}},
		"rules": [{"host": "api.github.com", "cidr": null, "position": 0, "http_methods": [], "paths": []}],
		"created_at": "2026-06-01T10:00:00Z", "updated_at": "2026-06-01T10:00:00Z"}}`))

	got, err := c.PutStaticSecret(context.Background(), "github/token", StaticSecretInput{
		ForeignID: "github/token",
		Name:      ptr("GitHub"),
		Labels:    Labels{"team": "infra"},
		Kind:      "github_token",
		ReplaceConfig: &ReplaceConfig{
			ProxyValue: "GITHUB_TOKEN", MatchHeaders: []string{"Authorization"}, Require: ptr(false),
		},
		Source: &SecretSource{SourceType: "env", Config: map[string]any{"var": "GITHUB_TOKEN"}},
		Rules:  []RequestRule{{Host: ptr("api.github.com")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[0], http.MethodPut, "/api/v1/static_secrets/github%2Ftoken")

	body := (*calls)[0].body
	for _, key := range []string{"foreign_id", "name", "description", "labels", "kind", "replace_config", "source", "rules"} {
		if _, ok := body[key]; !ok {
			t.Errorf("body is missing %q: %v", key, body)
		}
	}
	if _, ok := body["inject_config"]; ok {
		t.Errorf("body carries inject_config: %v", body)
	}
	if rc, _ := body["replace_config"].(map[string]any); rc["require"] != false {
		t.Errorf("replace_config.require = %v, want explicit false", rc["require"])
	}

	if got.ID != "ssr_1" || got.Kind != "github_token" || got.Source.Config["var"] != "GITHUB_TOKEN" {
		t.Errorf("decoded %+v", got)
	}
	if want := (Labels{"team": "infra", "tier": "1", "on": "true"}); !reflect.DeepEqual(got.Labels, want) {
		t.Errorf("labels = %v, want %v", got.Labels, want)
	}
	if len(got.Rules) != 1 || *got.Rules[0].Host != "api.github.com" {
		t.Errorf("rules = %+v", got.Rules)
	}
}

func TestControlPlaneSecretIsSent(t *testing.T) {
	c, calls := fakeConsole(t, respond(200, `{"data": {"id": "ssr_2", "source": {"source_type": "control_plane", "config": {}}}}`))
	_, err := c.PutStaticSecret(context.Background(), "ssr_2", StaticSecretInput{
		ForeignID:    "db",
		InjectConfig: &InjectConfig{Header: ptr("X-Token")},
		Source:       &SecretSource{SourceType: "control_plane", Config: map[string]any{}, Secret: ptr("s3cret")},
	})
	if err != nil {
		t.Fatal(err)
	}
	src, _ := (*calls)[0].body["source"].(map[string]any)
	if src["secret"] != "s3cret" {
		t.Errorf("source = %v", src)
	}
}

func TestLookupAndGetPaths(t *testing.T) {
	ok := respond(200, `{"data": {"id": "x"}}`)
	c, calls := fakeConsole(t, ok, ok, ok, ok, ok, ok, ok)
	ctx := context.Background()
	steps := []struct {
		run  func() error
		path string
	}{
		{func() error { _, err := c.GetStaticSecret(ctx, "ssr_1"); return err }, "/api/v1/static_secrets/ssr_1"},
		{func() error { _, err := c.LookupStaticSecret(ctx, "a b"); return err }, "/api/v1/static_secrets/lookup/a%20b"},
		{func() error { _, err := c.GetRole(ctx, "role_1"); return err }, "/api/v1/roles/role_1"},
		{func() error { _, err := c.LookupRole(ctx, "infra"); return err }, "/api/v1/roles/lookup/infra"},
		{func() error { _, err := c.GetPrincipal(ctx, "prn_1"); return err }, "/api/v1/principals/prn_1"},
		{func() error { _, err := c.LookupPrincipal(ctx, "slack-channel-c9"); return err }, "/api/v1/principals/lookup/slack-channel-c9"},
		{func() error { _, err := c.GetGrant(ctx, "grant_1"); return err }, "/api/v1/grants/grant_1"},
	}
	for i, s := range steps {
		if err := s.run(); err != nil {
			t.Fatal(err)
		}
		assertCall(t, (*calls)[i], http.MethodGet, s.path)
	}
}

func TestPutRoleSendsEveryField(t *testing.T) {
	ok := respond(200, `{"data": {"id": "role_1", "foreign_id": "platform", "name": null, "labels": {}}}`)
	c, calls := fakeConsole(t, ok, ok)
	ctx := context.Background()

	if _, err := c.PutRole(ctx, "role_1", RoleInput{ForeignID: "platform"}); err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[0], http.MethodPut, "/api/v1/roles/role_1")
	if want := map[string]any{"foreign_id": "platform", "name": nil, "labels": map[string]any{}}; !reflect.DeepEqual((*calls)[0].body, want) {
		t.Errorf("body = %v, want %v", (*calls)[0].body, want)
	}

	if _, err := c.PutRole(ctx, "platform", RoleInput{ForeignID: "platform", Name: ptr("Platform"), Labels: Labels{"team": "infra"}}); err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[1], http.MethodPut, "/api/v1/roles/platform")
	if want := map[string]any{"foreign_id": "platform", "name": "Platform", "labels": map[string]any{"team": "infra"}}; !reflect.DeepEqual((*calls)[1].body, want) {
		t.Errorf("body = %v, want %v", (*calls)[1].body, want)
	}
}

func TestSandboxAccessWritesByOIDOnly(t *testing.T) {
	c, calls := fakeConsole(t, respond(200, `{"data": {"id": "prn_1", "sandbox_repo_cache": "none", "sandbox_workflows_read_enabled": true}}`))
	ctx := context.Background()

	if _, err := c.UpdatePrincipalSandboxAccess(ctx, "slack-channel-c9", SandboxAccess{}); err == nil {
		t.Fatal("a foreign_id was accepted")
	}

	got, err := c.UpdatePrincipalSandboxAccess(ctx, "prn_1", SandboxAccess{RepoCache: ptr("none"), WorkflowsReadEnabled: ptr(true)})
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[0], http.MethodPut, "/api/v1/principals/prn_1")
	want := map[string]any{"sandbox_repo_cache": "none", "sandbox_workflows_read_enabled": true}
	if !reflect.DeepEqual((*calls)[0].body, want) {
		t.Errorf("body = %v, want %v", (*calls)[0].body, want)
	}
	if got.SandboxRepoCache != "none" || !got.SandboxWorkflowsReadEnabled {
		t.Errorf("decoded %+v", got)
	}
}

func TestPrincipalRoles(t *testing.T) {
	c, calls := fakeConsole(t,
		respond(201, `{"data": {"id": "role_1"}}`),
		respond(200, `{"data": [{"id": "role_1", "foreign_id": "infra"}]}`),
		respond(204, ``),
	)
	ctx := context.Background()

	if err := c.AssignRole(ctx, "prn_1", "role_1"); err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[0], http.MethodPost, "/api/v1/principals/prn_1/roles")
	if (*calls)[0].body["role_id"] != "role_1" {
		t.Errorf("body = %v", (*calls)[0].body)
	}

	roles, err := c.ListPrincipalRoles(ctx, "prn_1")
	if err != nil || len(roles) != 1 || roles[0].ID != "role_1" {
		t.Fatalf("roles = %+v, err = %v", roles, err)
	}

	if err := c.UnassignRole(ctx, "prn_1", "role_1"); err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[2], http.MethodDelete, "/api/v1/principals/prn_1/roles/role_1")
}

func TestGrants(t *testing.T) {
	c, calls := fakeConsole(t,
		respond(201, `{"data": {"id": "grant_1", "role_id": "role_1", "static_secret_id": "ssr_1"}}`),
		respond(200, `{"data": {"id": "grant_2", "principal_id": "prn_1", "hmac_secret_id": "hms_1"}}`),
		respond(204, ``),
	)
	ctx := context.Background()

	g, err := c.GrantToRole(ctx, "role_1", "ssr_1")
	if err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[0], http.MethodPost, "/api/v1/grants")
	if want := map[string]any{"role_id": "role_1", "static_secret_id": "ssr_1"}; !reflect.DeepEqual((*calls)[0].body, want) {
		t.Errorf("body = %v, want %v", (*calls)[0].body, want)
	}
	if g.SecretID() != "ssr_1" || *g.RoleID != "role_1" {
		t.Errorf("grant = %+v", g)
	}

	g, err = c.GrantToPrincipal(ctx, "prn_1", "hms_1")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"principal_id": "prn_1", "hmac_secret_id": "hms_1"}; !reflect.DeepEqual((*calls)[1].body, want) {
		t.Errorf("body = %v, want %v", (*calls)[1].body, want)
	}
	if g.SecretID() != "hms_1" {
		t.Errorf("grant = %+v", g)
	}

	if _, err := c.GrantToRole(ctx, "role_1", "github-token"); err == nil {
		t.Error("a foreign_id secret was accepted")
	}

	if err := c.DeleteGrant(ctx, "grant_1"); err != nil {
		t.Fatal(err)
	}
	assertCall(t, (*calls)[2], http.MethodDelete, "/api/v1/grants/grant_1")
}

func TestListPaginatesToExhaustion(t *testing.T) {
	page := func(n, total int, ids ...string) func(w http.ResponseWriter) {
		rows := make([]string, len(ids))
		for i, id := range ids {
			rows[i] = fmt.Sprintf(`{"id": %q, "role_id": "role_1", "static_secret_id": "ssr_%d"}`, id, i)
		}
		return respond(200, fmt.Sprintf(`{"data": [%s], "meta": {"page": %d, "limit": 200, "total": 3, "total_pages": %d}}`,
			strings.Join(rows, ","), n, total))
	}
	c, calls := fakeConsole(t, page(1, 2, "grant_1", "grant_2"), page(2, 2, "grant_3"))

	got, err := c.ListRoleGrants(context.Background(), "role_1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].ID != "grant_3" {
		t.Errorf("grants = %+v", got)
	}
	for i, q := range []string{"page=1&limit=200", "page=2&limit=200"} {
		if c := (*calls)[i]; c.path != "/api/v1/roles/role_1/grants" || c.query != q {
			t.Errorf("call %d = %s?%s", i, c.path, c.query)
		}
	}
}

func TestErrors(t *testing.T) {
	c, _ := fakeConsole(t,
		respond(404, `{"error": {"message": "Static secret not found"}}`),
		respond(422, `{"error": {"message": "validation failed", "details": {"base": ["must define one of inject_config or replace_config"], "name": ["can't be blank"]}}}`),
		respond(502, `<html>bad gateway</html>`),
		respond(204, ``),
	)
	ctx := context.Background()

	_, err := c.GetStaticSecret(ctx, "ssr_404")
	if !IsNotFound(err) {
		t.Fatalf("err = %v, want not found", err)
	}

	_, err = c.PutStaticSecret(ctx, "bad", StaticSecretInput{ForeignID: "bad"})
	if IsNotFound(err) || err == nil {
		t.Fatalf("err = %v", err)
	}
	want := "Centaur PUT /api/v1/static_secrets/bad returned 422: validation failed; base must define one of inject_config or replace_config; name can't be blank"
	if err.Error() != want {
		t.Errorf("err = %q\nwant  %q", err, want)
	}

	if _, err = c.GetRole(ctx, "role_1"); err == nil || !strings.Contains(err.Error(), "502: <html>bad gateway</html>") {
		t.Errorf("err = %v", err)
	}

	if err := c.DeleteStaticSecret(ctx, "ssr_1"); err != nil {
		t.Errorf("204 delete: %v", err)
	}
}

func TestWithHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		respond(200, `{"data":{"id":"r1"}}`)(w)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, "iak_test", WithHeaders(map[string]string{
		"CF-Access-Client-Id":     "id.access",
		"CF-Access-Client-Secret": "s3cret",
		"authorization":           "Bearer evil",
		"Content-Type":            "text/plain",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PutRole(context.Background(), "r1", RoleInput{ForeignID: "r"}); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"Cf-Access-Client-Id":     "id.access",
		"Cf-Access-Client-Secret": "s3cret",
		"Authorization":           "Bearer iak_test",
		"Content-Type":            "application/json",
	} {
		if v := got.Values(k); len(v) != 1 || v[0] != want {
			t.Errorf("%s = %q, want %q", k, v, want)
		}
	}
	if _, err := c.GetRole(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	if v := got.Values("Content-Type"); len(v) != 0 {
		t.Errorf("GET Content-Type = %q, want none", v)
	}
}

func TestWithHost(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Host
		respond(200, `{"data":{"id":"r1"}}`)(w)
	}))
	t.Cleanup(srv.Close)
	c, err := New(srv.URL, "iak_test", WithHost("console.example.com"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetRole(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	if got != "console.example.com" {
		t.Errorf("Host = %q, want console.example.com", got)
	}
}

func TestWithHostSetsTLSServerName(t *testing.T) {
	var gotHost, gotSNI string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHost, gotSNI = r.Host, r.TLS.ServerName
		respond(200, `{"data":{"id":"r1"}}`)(w)
	}))
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	newClient := func(host string) *Client {
		c, err := New(srv.URL, "iak_test", WithHost(host))
		if err != nil {
			t.Fatal(err)
		}
		tr, ok := c.http.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("Transport is %T", c.http.Transport)
		}
		tr.TLSClientConfig.RootCAs = roots
		return c
	}

	if _, err := newClient("example.com:8443").GetRole(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	if gotHost != "example.com:8443" || gotSNI != "example.com" {
		t.Errorf("Host = %q, SNI = %q, want example.com:8443 and example.com", gotHost, gotSNI)
	}
	if _, err := newClient("console.example.org").GetRole(context.Background(), "r1"); err == nil ||
		!strings.Contains(err.Error(), "console.example.org") {
		t.Errorf("err = %v, want a certificate error naming console.example.org", err)
	}
}
