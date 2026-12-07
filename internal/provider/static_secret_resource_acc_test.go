package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/WindKube/terraform-provider-centaur/internal/client"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func testAccForeignID() string {
	return "tfacc-" + sdkacctest.RandString(10)
}

func testAccCheckStaticSecretDestroyed(t *testing.T, foreignIDs ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		for _, fid := range foreignIDs {
			_, err := testAccClient(t).LookupStaticSecret(context.Background(), fid)
			if err == nil {
				return fmt.Errorf("static secret %q still exists", fid)
			}
			if !client.IsNotFound(err) {
				return err
			}
		}
		return nil
	}
}

func testAccStaticSecretGitHubConfig(fid, name, extraRule string) string {
	return fmt.Sprintf(`
resource "centaur_static_secret" "test" {
  foreign_id = %[1]q
  name       = %[2]q
  kind       = "github_token"

  replace_config = {
    proxy_value   = "GITHUB_TOKEN"
    match_headers = ["Authorization"]
    require       = false
  }

  source = {
    type = "env"
    var  = "GITHUB_TOKEN"
  }

  rules = [
    { host = "api.github.com" },
    { host = "github.com" },%[3]s
  ]
}
`, fid, name, extraRule)
}

func TestAccStaticSecret_githubToken(t *testing.T) {
	fid := testAccForeignID()
	addr := "centaur_static_secret.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps: []resource.TestStep{
			{
				Config: testAccStaticSecretGitHubConfig(fid, "GitHub token", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^ssr_`))),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("kind"), knownvalue.StringExact("github_token")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("labels"), knownvalue.MapSizeExact(0)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config").AtMapKey("require"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("rules"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"host": knownvalue.StringExact("api.github.com")}),
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"host": knownvalue.StringExact("github.com")}),
					})),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("source").AtMapKey("var"), knownvalue.StringExact("GITHUB_TOKEN")),
				},
			},
			{
				Config: testAccStaticSecretGitHubConfig(fid, "GitHub", "\n    { host = \"api.githubcopilot.com\" },"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact("GitHub")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("rules"), knownvalue.ListSizeExact(3)),
				},
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     fid,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccStaticSecret_githubTokenDefaults(t *testing.T) {
	fid := testAccForeignID()
	addr := "centaur_static_secret.test"
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf(`
resource "centaur_static_secret" "test" {
  foreign_id = %q
  kind       = "github_token"
  source     = { type = "env", var = "GITHUB_TOKEN" }
}
`, fid),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"proxy_value":   knownvalue.StringExact("GITHUB_TOKEN"),
						"match_headers": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("Authorization")}),
						"match_body":    knownvalue.Null(),
						"match_path":    knownvalue.Null(),
						"match_query":   knownvalue.Null(),
						"require":       knownvalue.Bool(false),
					})),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("rules"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"host": knownvalue.StringExact("api.github.com")}),
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"host": knownvalue.StringExact("github.com")}),
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"host": knownvalue.StringExact("api.githubcopilot.com")}),
					})),
				},
			},
		},
	})
}

func testAccStaticSecretSourceConfig(fid, source string) string {
	return fmt.Sprintf(`
resource "centaur_static_secret" "test" {
  foreign_id  = %[1]q
  name        = "tfacc"
  description = "managed by acceptance tests"
  labels      = { team = "platform", tier = "1" }

  inject_config = {
    header    = "Authorization"
    formatter = "Bearer {{ .Value }}"
  }

  source = %[2]s

  rules = [
    { host = "api.example.com", http_methods = ["GET", "POST"], paths = ["/v1/"] },
    { cidr = "10.20.0.0/16" },
  ]
}
`, fid, source)
}

func TestAccStaticSecret_sources(t *testing.T) {
	fid := testAccForeignID()
	addr := "centaur_static_secret.test"
	update := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
	}
	step := func(source string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:            testAccStaticSecretSourceConfig(fid, source),
			ConfigStateChecks: checks,
		}
	}
	src := func(attr string, v knownvalue.Check) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(addr, tfjsonpath.New("source").AtMapKey(attr), v)
	}

	steps := []resource.TestStep{
		step(`{ type = "env", var = "API_TOKEN", json_key = "token", ttl = "5m" }`,
			src("type", knownvalue.StringExact("env")), src("ttl", knownvalue.StringExact("5m")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("labels").AtMapKey("tier"), knownvalue.StringExact("1"))),
		step(`{ type = "aws_sm", secret_id = "prod/api", region = "eu-west-1" }`,
			src("secret_id", knownvalue.StringExact("prod/api")), src("var", knownvalue.Null())),
		step(`{ type = "aws_ssm", name = "/prod/api", region = "eu-west-1", with_decryption = true }`,
			src("with_decryption", knownvalue.Bool(true))),
		step(`{ type = "1password", secret_ref = "op://vault/api/token", token_env = "OP_TOKEN" }`,
			src("secret_ref", knownvalue.StringExact("op://vault/api/token"))),
		step(`{ type = "1password_connect", secret_ref = "op://vault/api/token", host_env = "OP_HOST", token_env = "OP_TOKEN" }`,
			src("host_env", knownvalue.StringExact("OP_HOST"))),
		step(`{ type = "control_plane", value = "s3cret" }`,
			src("value", knownvalue.StringExact("s3cret"))),
	}
	for i := 1; i < len(steps); i++ {
		steps[i].ConfigPlanChecks = update
	}
	steps = append(steps, resource.TestStep{
		ResourceName:            addr,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: []string{"source.value"},
	})

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps:                    steps,
	})
}

func TestAccStaticSecret_customReplace(t *testing.T) {
	fid := testAccForeignID()
	addr := "centaur_static_secret.test"
	config := func(conf string) string {
		return fmt.Sprintf(`
resource "centaur_static_secret" "test" {
  foreign_id = %q
  %s
  source     = { type = "env", var = "API_KEY" }
  rules      = [{ host = "api.example.com" }]
}
`, fid, conf)
	}
	update := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps: []resource.TestStep{
			{Config: config(`inject_config = { header = "X-Api-Key" }`)},
			{
				Config:           config(`replace_config = { proxy_value = "PLACEHOLDER", match_headers = ["X-Api-Key"] }`),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("inject_config"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"proxy_value":   knownvalue.StringExact("PLACEHOLDER"),
						"match_headers": knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("X-Api-Key")}),
						"match_body":    knownvalue.Null(),
						"match_path":    knownvalue.Null(),
						"match_query":   knownvalue.Null(),
						"require":       knownvalue.Null(),
					})),
				},
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config:           config(`replace_config = { proxy_value = "PLACEHOLDER", match_headers = [], match_body = true, match_path = false, match_query = true, require = true }`),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config").AtMapKey("match_headers"), knownvalue.ListSizeExact(0)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config").AtMapKey("match_path"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config").AtMapKey("require"), knownvalue.Bool(true)),
				},
			},
			{
				Config:           config(`inject_config = { query_param = "key" }`),
				ConfigPlanChecks: update,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("replace_config"), knownvalue.Null()),
				},
			},
		},
	})
}

func TestAccStaticSecret_writeOnlyValue(t *testing.T) {
	fid := testAccForeignID()
	addr := "centaur_static_secret.test"
	config := func(version int) string {
		return testAccStaticSecretSourceConfig(fid, fmt.Sprintf(
			`{ type = "control_plane", value_wo = "s3cret-%[1]d", value_wo_version = %[1]d }`, version))
	}
	resource.ParallelTest(t, resource.TestCase{
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps: []resource.TestStep{
			{
				Config: config(1),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("source").AtMapKey("value_wo"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("source").AtMapKey("value_wo_version"), knownvalue.Int64Exact(1)),
				},
			},
			{
				Config: config(2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
			},
		},
	})
}

func TestAccStaticSecret_drift(t *testing.T) {
	fid := testAccForeignID()
	addr := "centaur_static_secret.test"
	config := testAccStaticSecretSourceConfig(fid, `{ type = "env", var = "API_TOKEN" }`)
	var id string
	ctx := context.Background()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckStaticSecretDestroyed(t, fid),
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					id = s.RootModule().Resources[addr].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() {
					c := testAccClient(t)
					s, err := c.GetStaticSecret(ctx, id)
					if err != nil {
						t.Fatal(err)
					}
					in := client.StaticSecretInput{
						ForeignID: fid, Name: s.Name, Description: s.Description, Labels: s.Labels, Kind: s.Kind,
						InjectConfig: s.InjectConfig, Source: s.Source,
						Rules: []client.RequestRule{{Host: s.Rules[0].Host}},
					}
					in.Source.Config["var"] = "OTHER"
					if _, err := c.PutStaticSecret(ctx, id, in); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("source").AtMapKey("var"), knownvalue.StringExact("API_TOKEN")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("rules"), knownvalue.ListSizeExact(2)),
				},
			},
			{
				PreConfig: func() {
					if err := testAccClient(t).DeleteStaticSecret(ctx, id); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

func TestAccStaticSecret_refusesExisting(t *testing.T) {
	fid := testAccForeignID()
	resource.ParallelTest(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			ctx := context.Background()
			c := testAccClient(t)
			s, err := c.PutStaticSecret(ctx, fid, client.StaticSecretInput{
				ForeignID:    fid,
				Labels:       client.Labels{},
				Kind:         "custom",
				InjectConfig: &client.InjectConfig{Header: ptr("X-Token")},
				Source:       &client.SecretSource{SourceType: "env", Config: map[string]any{"var": "X"}},
				Rules:        []client.RequestRule{{Host: ptr("example.com")}},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = c.DeleteStaticSecret(ctx, s.ID) })
		},
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      testAccStaticSecretSourceConfig(fid, `{ type = "env", var = "X" }`),
			ExpectError: regexp.MustCompile(`already exists`),
		}},
	})
}

func ptr[T any](v T) *T { return &v }
