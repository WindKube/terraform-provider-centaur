package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestPrincipalLabelsDropsRepoCache(t *testing.T) {
	got := principalLabels(&client.Principal{Labels: client.Labels{"team": "ops", repoCacheLabel: "all"}})
	if want := (client.Labels{"team": "ops"}); !reflect.DeepEqual(got, want) {
		t.Errorf("labels = %v, want %v", got, want)
	}
}

func TestResolveIDs(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/principals/lookup/slack-channel-c9":
			_, _ = io.WriteString(w, `{"data": {"id": "prn_9"}}`)
		case "/api/v1/roles/lookup/infra":
			_, _ = io.WriteString(w, `{"data": {"id": "role_1"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := client.New(srv.URL, "iak_test")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	for _, tc := range []struct {
		resolve func(context.Context, *client.Client, string) (string, error)
		ref     string
		want    string
	}{
		{resolvePrincipalID, "prn_1", "prn_1"},
		{resolvePrincipalID, "slack-channel-c9", "prn_9"},
		{resolveRoleID, "role_2", "role_2"},
		{resolveRoleID, "infra", "role_1"},
	} {
		got, err := tc.resolve(ctx, c, tc.ref)
		if err != nil || got != tc.want {
			t.Errorf("resolve(%q) = %q, %v; want %q", tc.ref, got, err, tc.want)
		}
	}
	if want := []string{"/api/v1/principals/lookup/slack-channel-c9", "/api/v1/roles/lookup/infra"}; !reflect.DeepEqual(paths, want) {
		t.Errorf("requests = %v, want %v", paths, want)
	}

	if _, err := resolveRoleID(ctx, c, "missing"); !client.IsNotFound(err) {
		t.Errorf("err = %v, want not found", err)
	}
}

func TestOIDValidators(t *testing.T) {
	for _, tc := range []struct {
		v     validator.String
		value string
		ok    bool
	}{
		{oidValidator(staticSecretPrefix), "ssr_abc", true},
		{oidValidator(staticSecretPrefix), "github-token", false},
		{oidValidator(staticSecretPrefix), "ssr_", false},
		{noPrefix{roleOIDPrefix}, "platform", true},
		{noPrefix{roleOIDPrefix}, "role_x", false},
	} {
		var resp validator.StringResponse
		tc.v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(tc.value)}, &resp)
		if resp.Diagnostics.HasError() == tc.ok {
			t.Errorf("%T(%q): errors = %v, want ok = %v", tc.v, tc.value, resp.Diagnostics, tc.ok)
		}
	}
}
