# Terraform Provider for Centaur

Manage [Centaur](https://github.com/paradigmxyz/centaur) secrets, roles and grants through the Console admin API with Terraform or OpenTofu. Built with the [Terraform Plugin Framework](https://github.com/hashicorp/terraform-plugin-framework).

```terraform
provider "centaur" {
  endpoint = "https://console.example.com" # or CENTAUR_ENDPOINT
  api_key  = var.centaur_api_key           # or CENTAUR_API_KEY
}
```

The API key comes from the Console's API Keys page and must belong to an active admin. Tested against Centaur chart `centaur-0.1.242`. Design and API notes: [docs/design.md](docs/design.md).

## Development

```sh
make build test lint   # build, unit tests, golangci-lint
make generate          # regenerate docs/ from the schema and examples/
make testacc           # acceptance tests; needs CENTAUR_ENDPOINT and CENTAUR_API_KEY
```
