package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccPrincipalSandboxAccess(t *testing.T) {
	p := testAccPrincipal(t)
	c := testAccClient(t)
	const addr = "centaur_principal_sandbox_access.test"
	config := func(body string) string {
		return fmt.Sprintf("resource \"centaur_principal_sandbox_access\" \"test\" {\n  principal_id = %q\n%s}\n", p.ID, body)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			got, err := c.GetPrincipal(context.Background(), p.ID)
			if err != nil {
				return err
			}
			if got.SandboxRepoCache != "none" || !got.SandboxObservabilityEnabled {
				return fmt.Errorf("destroy changed the principal's settings: %+v", got)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      config("  repo_cache = \"everything\"\n"),
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config: config("  repo_cache = \"all\"\n  workflows_read_enabled = true\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", p.ID),
					resource.TestCheckResourceAttr(addr, "repo_cache", "all"),
					resource.TestCheckResourceAttr(addr, "workflows_read_enabled", "true"),
					resource.TestCheckResourceAttr(addr, "workflows_write_enabled", fmt.Sprint(p.SandboxWorkflowsWriteEnabled)),
					resource.TestCheckResourceAttr(addr, "observability_enabled", fmt.Sprint(p.SandboxObservabilityEnabled)),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     *p.ForeignID,
				ImportStateVerify: true,
			},
			{
				Config: config("  repo_cache = \"none\"\n  workflows_read_enabled = true\n  observability_enabled = true\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "repo_cache", "none"),
					resource.TestCheckResourceAttr(addr, "observability_enabled", "true"),
				),
			},
			{
				PreConfig: func() {
					if _, err := c.UpdatePrincipalSandboxAccess(context.Background(), p.ID, client.SandboxAccess{RepoCache: new("public")}); err != nil {
						t.Fatal(err)
					}
				},
				Config: config("  repo_cache = \"none\"\n  workflows_read_enabled = true\n  observability_enabled = true\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckResourceAttr(addr, "repo_cache", "none"),
			},
			{
				Config: config("  repo_cache = \"none\"\n  observability_enabled = true\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.TestCheckResourceAttr(addr, "workflows_read_enabled", "true"),
			},
		},
	})
}

func TestAccPrincipalSandboxAccess_missingPrincipal(t *testing.T) {
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
resource "centaur_principal_sandbox_access" "test" {
  principal_id = "prn_tfaccmissing"
  repo_cache   = "none"
}
`,
			ExpectError: regexp.MustCompile(`returned 404`),
		}},
	})
}
