package provider

import (
	"context"
	"os"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"centaur": providerserver.NewProtocol6WithError(New("test")()),
}

func testAccPreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{"CENTAUR_ENDPOINT", "CENTAUR_API_KEY"} {
		if os.Getenv(env) == "" {
			t.Fatalf("%s must be set for acceptance tests", env)
		}
	}
}

// testAccClient talks to the Console directly, to arrange and verify state out of band.
func testAccClient(t *testing.T) *client.Client {
	t.Helper()
	c, err := client.New(os.Getenv("CENTAUR_ENDPOINT"), os.Getenv("CENTAUR_API_KEY"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAccProvider_connects(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `provider "centaur" {}`,
			Check: func(*terraform.State) error {
				_, err := testAccClient(t).LookupRole(context.Background(), "infra")
				return err
			},
		}},
	})
}
