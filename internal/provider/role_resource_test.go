package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccRoleResource(t *testing.T) {
	testAccSkip(t)
	fid := testAccName("role")
	c := testAccClient(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())

	config := func(body string) string {
		return fmt.Sprintf("resource \"centaur_role\" \"test\" {\n  foreign_id = %q\n%s}\n", fid, body)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckRoleDestroyed(c, fid),
		Steps: []resource.TestStep{
			{
				Config:      `resource "centaur_role" "bad" { foreign_id = "role_123" }`,
				ExpectError: regexp.MustCompile(`must not start with "role_"`),
			},
			{
				Config: config("  name = \"Platform\"\n  labels = { team = \"tfacc\" }\n"),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue("centaur_role.test", tfjsonpath.New("id")),
					statecheck.ExpectKnownValue("centaur_role.test", tfjsonpath.New("name"), knownvalue.StringExact("Platform")),
					statecheck.ExpectKnownValue("centaur_role.test", tfjsonpath.New("labels"), knownvalue.MapExact(map[string]knownvalue.Check{
						"team": knownvalue.StringExact("tfacc"),
					})),
				},
			},
			{
				ResourceName:      "centaur_role.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "centaur_role.test",
				ImportState:       true,
				ImportStateId:     fid,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					role, err := c.LookupRole(context.Background(), fid)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := c.PutRole(context.Background(), role.ID, client.RoleInput{ForeignID: fid, Name: new("Renamed in Console")}); err != nil {
						t.Fatal(err)
					}
				},
				Config: config("  name = \"Platform\"\n  labels = { team = \"tfacc\" }\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("centaur_role.test", plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("centaur_role.test", tfjsonpath.New("name"), knownvalue.StringExact("Platform")),
				},
			},
			{
				Config: config(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("centaur_role.test", plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue("centaur_role.test", tfjsonpath.New("id")),
					statecheck.ExpectKnownValue("centaur_role.test", tfjsonpath.New("name"), knownvalue.Null()),
					statecheck.ExpectKnownValue("centaur_role.test", tfjsonpath.New("labels"), knownvalue.Null()),
				},
				Check: func(*terraform.State) error {
					role, err := c.LookupRole(context.Background(), fid)
					if err != nil {
						return err
					}
					if role.Name != nil || len(role.Labels) != 0 {
						return fmt.Errorf("name %v and labels %v were not cleared", role.Name, role.Labels)
					}
					return nil
				},
			},
		},
	})
}

func TestAccRoleResource_refusesExisting(t *testing.T) {
	role := testAccRole(t)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      fmt.Sprintf(`resource "centaur_role" "test" { foreign_id = %q }`, *role.ForeignID),
			ExpectError: regexp.MustCompile(`Role already exists`),
		}},
	})
}

func testAccCheckRoleDestroyed(c *client.Client, fid string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		_, err := c.LookupRole(context.Background(), fid)
		if client.IsNotFound(err) {
			return nil
		}
		if err == nil {
			return fmt.Errorf("role %s still exists", fid)
		}
		return err
	}
}
