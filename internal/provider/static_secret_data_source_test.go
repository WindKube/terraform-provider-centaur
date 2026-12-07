package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestStaticSecretDataSourceNeedsOneSelector(t *testing.T) {
	for name, body := range map[string]string{
		"neither": ``,
		"both":    `id = "ssr_1"` + "\n" + `foreign_id = "a"`,
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      unitProviderConfig + "data \"centaur_static_secret\" \"t\" {\n" + body + "\n}",
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(`Invalid Attribute Combination|Missing Attribute Configuration`),
				}},
			})
		})
	}
}
