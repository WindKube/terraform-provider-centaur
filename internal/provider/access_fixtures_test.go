package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
)

// testAccSkip skips before fixtures touch the Console, which resource.Test would only do later.
func testAccSkip(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}
}

func testAccName(kind string) string {
	return "tfacc-" + kind + "-" + acctest.RandString(10)
}

// testAccPrincipal creates a principal with POST /principals, as Centaur would on
// first use. The bearer API cannot delete principals, so it outlives the test.
func testAccPrincipal(t *testing.T) *client.Principal {
	t.Helper()
	testAccSkip(t)
	body, _ := json.Marshal(map[string]any{"data": map[string]any{
		"foreign_id": testAccName("principal"),
		"name":       "Terraform acceptance test",
	}})
	endpoint := strings.TrimRight(os.Getenv("CENTAUR_ENDPOINT"), "/") + "/api/v1/principals"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("CENTAUR_API_KEY"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Data client.Principal `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("creating principal: status %d, err %v", resp.StatusCode, err)
	}
	return &out.Data
}

func testAccRole(t *testing.T) *client.Role {
	t.Helper()
	testAccSkip(t)
	c := testAccClient(t)
	fid := testAccName("role")
	role, err := c.PutRole(context.Background(), fid, client.RoleInput{ForeignID: fid})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.DeleteRole(context.Background(), role.ID); err != nil && !client.IsNotFound(err) {
			t.Errorf("deleting role %s: %v", role.ID, err)
		}
	})
	return role
}

func testAccStaticSecret(t *testing.T) *client.StaticSecret {
	t.Helper()
	testAccSkip(t)
	c := testAccClient(t)
	fid := testAccName("secret")
	header := "X-Tfacc"
	secret, err := c.PutStaticSecret(context.Background(), fid, client.StaticSecretInput{
		ForeignID:    fid,
		Labels:       client.Labels{},
		InjectConfig: &client.InjectConfig{Header: &header},
		Source:       &client.SecretSource{SourceType: "env", Config: map[string]any{"var": "TFACC_SECRET"}},
		Rules:        []client.RequestRule{{Host: new("tfacc.example.com")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.DeleteStaticSecret(context.Background(), secret.ID); err != nil && !client.IsNotFound(err) {
			t.Errorf("deleting static secret %s: %v", secret.ID, err)
		}
	})
	return secret
}
