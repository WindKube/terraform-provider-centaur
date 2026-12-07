package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccRoleDataSource(t *testing.T) {
	role := testAccRole(t)
	name := "Data source test"
	if _, err := testAccClient(t).PutRole(context.Background(), role.ID, client.RoleInput{
		ForeignID: *role.ForeignID, Name: &name, Labels: client.Labels{"team": "tfacc"},
	}); err != nil {
		t.Fatal(err)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "centaur_role" "both" {
  foreign_id = "infra"
  id         = "role_x"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config: fmt.Sprintf(`
data "centaur_role" "by_foreign_id" {
  foreign_id = %q
}

data "centaur_role" "by_id" {
  id = data.centaur_role.by_foreign_id.id
}

data "centaur_role" "infra" {
  foreign_id = "infra"
}
`, *role.ForeignID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.centaur_role.by_foreign_id", "id", role.ID),
					resource.TestCheckResourceAttr("data.centaur_role.by_foreign_id", "name", name),
					resource.TestCheckResourceAttr("data.centaur_role.by_foreign_id", "labels.team", "tfacc"),
					resource.TestCheckResourceAttr("data.centaur_role.by_id", "foreign_id", *role.ForeignID),
					resource.TestCheckResourceAttr("data.centaur_role.by_id", "name", name),
					resource.TestMatchResourceAttr("data.centaur_role.infra", "id", regexp.MustCompile(`^role_`)),
					resource.TestCheckResourceAttr("data.centaur_role.infra", "labels.managed-by", "centaur"),
				),
			},
			{
				Config:      `data "centaur_role" "missing" { foreign_id = "tfacc-no-such-role" }`,
				ExpectError: regexp.MustCompile(`Role not found`),
			},
		},
	})
}

func TestAccPrincipalDataSource(t *testing.T) {
	p := testAccPrincipal(t)
	role := testAccRole(t)
	c := testAccClient(t)
	if err := c.AssignRole(context.Background(), p.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdatePrincipalSandboxAccess(context.Background(), p.ID, client.SandboxAccess{
		RepoCache: new("public"), WorkflowsReadEnabled: new(true), WorkflowsWriteEnabled: new(false),
	}); err != nil {
		t.Fatal(err)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
data "centaur_principal" "by_foreign_id" {
  foreign_id = %q
}

data "centaur_principal" "by_id" {
  id = data.centaur_principal.by_foreign_id.id
}
`, *p.ForeignID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.centaur_principal.by_foreign_id", "id", p.ID),
					resource.TestCheckResourceAttr("data.centaur_principal.by_foreign_id", "name", "Terraform acceptance test"),
					resource.TestCheckResourceAttr("data.centaur_principal.by_foreign_id", "repo_cache", "public"),
					resource.TestCheckResourceAttr("data.centaur_principal.by_foreign_id", "workflows_read_enabled", "true"),
					resource.TestCheckResourceAttr("data.centaur_principal.by_foreign_id", "workflows_write_enabled", "false"),
					resource.TestCheckNoResourceAttr("data.centaur_principal.by_foreign_id", "labels.centaur.sandbox_repo_cache"),
					resource.TestCheckTypeSetElemAttr("data.centaur_principal.by_foreign_id", "role_ids.*", role.ID),
					resource.TestCheckResourceAttr("data.centaur_principal.by_id", "foreign_id", *p.ForeignID),
				),
			},
			{
				Config:      `data "centaur_principal" "missing" { foreign_id = "tfacc-no-such-principal" }`,
				ExpectError: regexp.MustCompile(`Principal not found`),
			},
		},
	})
}
