package provider

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// Grant a secret to the api-rs-owned infra role, and give a principal Centaur
// created a Terraform-managed role and sandbox access.
func TestAccAccessScenario(t *testing.T) {
	secret := testAccStaticSecret(t)
	p := testAccPrincipal(t)
	c := testAccClient(t)
	roleFID := testAccName("role")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			ctx := context.Background()
			infra, err := c.LookupRole(ctx, "infra")
			if err != nil {
				return err
			}
			grants, err := c.ListRoleGrants(ctx, infra.ID)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(grants, func(g client.Grant) bool { return g.SecretID() == secret.ID }) {
				return fmt.Errorf("infra still holds %s", secret.ID)
			}
			if _, err := c.LookupRole(ctx, roleFID); !client.IsNotFound(err) {
				return fmt.Errorf("role %s was not deleted (%v)", roleFID, err)
			}
			return nil
		},
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
data "centaur_role" "infra" {
  foreign_id = "infra"
}

data "centaur_principal" "channel" {
  foreign_id = %[1]q
}

resource "centaur_role_secret_grant" "infra" {
  role_id   = data.centaur_role.infra.id
  secret_id = %[2]q
}

resource "centaur_role" "platform" {
  foreign_id = %[3]q
  name       = "Platform"
}

resource "centaur_principal_role" "channel_platform" {
  principal_id = data.centaur_principal.channel.id
  role_id      = centaur_role.platform.id
}

resource "centaur_principal_sandbox_access" "channel" {
  principal_id           = data.centaur_principal.channel.id
  repo_cache             = "public"
  workflows_read_enabled = true
}
`, *p.ForeignID, secret.ID, roleFID),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttrPair("centaur_role_secret_grant.infra", "role_id", "data.centaur_role.infra", "id"),
				resource.TestCheckResourceAttr("centaur_principal_role.channel_platform", "principal_id", p.ID),
				resource.TestCheckResourceAttr("centaur_principal_sandbox_access.channel", "repo_cache", "public"),
				func(*terraform.State) error {
					ctx := context.Background()
					effective, err := c.GetPrincipal(ctx, p.ID)
					if err != nil {
						return err
					}
					if effective.SandboxRepoCache != "public" || !effective.SandboxWorkflowsReadEnabled {
						return fmt.Errorf("sandbox access not applied: %+v", effective)
					}
					roles, err := c.ListPrincipalRoles(ctx, p.ID)
					if err != nil {
						return err
					}
					if !slices.ContainsFunc(roles, func(r client.Role) bool { return r.ForeignID != nil && *r.ForeignID == roleFID }) {
						return fmt.Errorf("principal does not hold %s", roleFID)
					}
					return nil
				},
			),
		}},
	})
}
