package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccStaticSecretDataSource(t *testing.T) {
	fid := testAccForeignID()
	config := testAccStaticSecretSourceConfig(fid, `{ type = "aws_ssm", name = "/prod/api", with_decryption = true }`) + `
data "centaur_static_secret" "by_id" {
  id = centaur_static_secret.test.id
}

data "centaur_static_secret" "by_foreign_id" {
  foreign_id = centaur_static_secret.test.foreign_id
}
`
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.centaur_static_secret.by_id", "data.centaur_static_secret.by_foreign_id"} {
		for _, attr := range []string{"id", "foreign_id", "name", "description", "labels", "kind", "inject_config", "replace_config", "rules"} {
			checks = append(checks, statecheck.CompareValuePairs(ds, tfjsonpath.New(attr), "centaur_static_secret.test", tfjsonpath.New(attr), compare.ValuesSame()))
		}
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("source").AtMapKey("name"), knownvalue.StringExact("/prod/api")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("source").AtMapKey("with_decryption"), knownvalue.Bool(true)),
		)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps: []resource.TestStep{
			{Config: config, ConfigStateChecks: checks},
			{
				Config:      fmt.Sprintf("data \"centaur_static_secret\" \"missing\" {\n  foreign_id = %q\n}\n", fid+"-missing"),
				ExpectError: regexp.MustCompile(`Static secret not found`),
			},
		},
	})
}
