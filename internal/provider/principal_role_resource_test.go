package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccPrincipalRole(t *testing.T) {
	p := testAccPrincipal(t)
	first, second := testAccRole(t), testAccRole(t)
	c := testAccClient(t)
	config := func(roleID string) string {
		return fmt.Sprintf("resource \"centaur_principal_role\" \"test\" {\n  principal_id = %q\n  role_id = %q\n}\n", p.ID, roleID)
	}
	holds := func(roleID string) (bool, error) {
		roles, err := c.ListPrincipalRoles(context.Background(), p.ID)
		for _, r := range roles {
			if r.ID == roleID {
				return true, err
			}
		}
		return false, err
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			for _, r := range []string{first.ID, second.ID} {
				if held, err := holds(r); err != nil || held {
					return fmt.Errorf("principal still holds %s (%v)", r, err)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      config(*first.ForeignID),
				ExpectError: regexp.MustCompile(`must be an OID starting with role_`),
			},
			{
				Config: config(first.ID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("centaur_principal_role.test", "id", p.ID+"/"+first.ID),
					func(*terraform.State) error {
						if held, err := holds(first.ID); err != nil || !held {
							return fmt.Errorf("role not assigned (%v)", err)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "centaur_principal_role.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      "centaur_principal_role.test",
				ImportState:       true,
				ImportStateId:     *p.ForeignID + "/" + *first.ForeignID,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					if err := c.UnassignRole(context.Background(), p.ID, first.ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: config(first.ID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("centaur_principal_role.test", plancheck.ResourceActionCreate)},
				},
			},
			{
				Config: config(second.ID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("centaur_principal_role.test", plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: func(*terraform.State) error {
					if held, err := holds(first.ID); err != nil || held {
						return fmt.Errorf("old role still assigned (%v)", err)
					}
					return nil
				},
			},
		},
	})
}

func TestAccPrincipalRole_refusesExisting(t *testing.T) {
	p := testAccPrincipal(t)
	role := testAccRole(t)
	if err := testAccClient(t).AssignRole(context.Background(), p.ID, role.ID); err != nil {
		t.Fatal(err)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      fmt.Sprintf("resource \"centaur_principal_role\" \"test\" {\n  principal_id = %q\n  role_id = %q\n}\n", p.ID, role.ID),
			ExpectError: regexp.MustCompile(`Role already assigned`),
		}},
	})
}
