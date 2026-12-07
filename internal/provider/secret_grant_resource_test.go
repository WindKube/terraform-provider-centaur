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

type grantTestCase struct {
	resourceType string
	attr         string
	granteeID    string
	granteeFID   string
	list         func(context.Context, string) ([]client.Grant, error)
	grant        func(context.Context, string, string) (*client.Grant, error)
}

func roleGrantTestCase(t *testing.T) grantTestCase {
	role := testAccRole(t)
	c := testAccClient(t)
	return grantTestCase{"centaur_role_secret_grant", "role_id", role.ID, *role.ForeignID, c.ListRoleGrants, c.GrantToRole}
}

func principalGrantTestCase(t *testing.T) grantTestCase {
	p := testAccPrincipal(t)
	c := testAccClient(t)
	return grantTestCase{"centaur_principal_secret_grant", "principal_id", p.ID, *p.ForeignID, c.ListPrincipalGrants, c.GrantToPrincipal}
}

func TestAccRoleSecretGrant(t *testing.T) {
	testAccSecretGrant(t, roleGrantTestCase(t))
}

func TestAccPrincipalSecretGrant(t *testing.T) {
	testAccSecretGrant(t, principalGrantTestCase(t))
}

func TestAccRoleSecretGrant_refusesExisting(t *testing.T) {
	testAccSecretGrantRefusesExisting(t, roleGrantTestCase(t))
}

func TestAccPrincipalSecretGrant_refusesExisting(t *testing.T) {
	testAccSecretGrantRefusesExisting(t, principalGrantTestCase(t))
}

func testAccSecretGrant(t *testing.T, tc grantTestCase) {
	first, second := testAccStaticSecret(t), testAccStaticSecret(t)
	addr := tc.resourceType + ".test"
	config := func(secretID string) string {
		return fmt.Sprintf("resource %q \"test\" {\n  %s = %q\n  secret_id = %q\n}\n", tc.resourceType, tc.attr, tc.granteeID, secretID)
	}
	grantFor := func(secretID string) (*client.Grant, error) {
		grants, err := tc.list(context.Background(), tc.granteeID)
		if err != nil {
			return nil, err
		}
		for i := range grants {
			if grants[i].SecretID() == secretID {
				return &grants[i], nil
			}
		}
		return nil, nil
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			for _, s := range []string{first.ID, second.ID} {
				if g, err := grantFor(s); err != nil || g != nil {
					return fmt.Errorf("grant for %s still exists (%v)", s, err)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config:      config(*first.ForeignID),
				ExpectError: regexp.MustCompile(`must be an OID starting with ssr_`),
			},
			{
				Config: config(first.ID),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr(addr, "id", regexp.MustCompile(`^grant_`)),
					resource.TestCheckResourceAttr(addr, tc.attr, tc.granteeID),
					resource.TestCheckResourceAttr(addr, "secret_id", first.ID),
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
				ImportStateId:     tc.granteeFID + "/" + *first.ForeignID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     tc.granteeID + "/" + first.ID,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					g, err := grantFor(first.ID)
					if err != nil || g == nil {
						t.Fatalf("grant not found: %v", err)
					}
					if err := testAccClient(t).DeleteGrant(context.Background(), g.ID); err != nil {
						t.Fatal(err)
					}
				},
				Config: config(first.ID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
			{
				Config: config(second.ID),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: func(*terraform.State) error {
					if g, err := grantFor(first.ID); err != nil || g != nil {
						return fmt.Errorf("old grant was not removed (%v)", err)
					}
					return nil
				},
			},
		},
	})
}

func testAccSecretGrantRefusesExisting(t *testing.T, tc grantTestCase) {
	secret := testAccStaticSecret(t)
	if _, err := tc.grant(context.Background(), tc.granteeID, secret.ID); err != nil {
		t.Fatal(err)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      fmt.Sprintf("resource %q \"test\" {\n  %s = %q\n  secret_id = %q\n}\n", tc.resourceType, tc.attr, tc.granteeID, secret.ID),
			ExpectError: regexp.MustCompile(`Grant already exists`),
		}},
	})
}
