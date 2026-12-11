# Terraform Provider for Centaur

Manage [Centaur](https://github.com/paradigmxyz/centaur) secrets, roles and grants through the Console admin API with Terraform or OpenTofu. Built with the [Terraform Plugin Framework](https://github.com/hashicorp/terraform-plugin-framework).

> [!IMPORTANT]
> Tested against Centaur [v2026.12.4](https://github.com/paradigmxyz/centaur/releases/tag/v2026.12.4).

```terraform
provider "centaur" {
  endpoint = "https://console.example.com" # or CENTAUR_ENDPOINT
  api_key  = var.centaur_api_key           # or CENTAUR_API_KEY
}
```

The API key comes from the Console's API Keys page and must belong to an active admin.

Behind [Cloudflare Access](https://developers.cloudflare.com/cloudflare-one/identity/service-tokens/), send a service token with `http.headers` (or `CENTAUR_HEADERS` as a JSON object). Read it with an ephemeral resource (Terraform 1.10+) so the secret stays out of state:

```terraform
ephemeral "vault_kv_secret_v2" "cf_access" {
  mount = "secret"
  name  = "centaur/cf-access"
}

provider "centaur" {
  endpoint = "https://console.example.com"
  api_key  = var.centaur_api_key
  http = {
    headers = {
      "CF-Access-Client-Id"     = ephemeral.vault_kv_secret_v2.cf_access.data["client_id"]
      "CF-Access-Client-Secret" = ephemeral.vault_kv_secret_v2.cf_access.data["client_secret"]
    }
  }
}
```

`http.host` (or `CENTAUR_HOST_HEADER`) overrides the `Host` header while connections still go to `endpoint`; for `https` it is also the name the certificate is checked against. It is mainly for testing: a Console reached through an IP, a port-forward or an ingress before DNS exists, or one virtual host behind a shared ingress.

```terraform
provider "centaur" {
  endpoint = "https://203.0.113.10"
  api_key  = var.centaur_api_key
  http = {
    host = "console.example.com"
  }
}
```

> [!WARNING]
> v0.4.0 moved the top-level `headers` attribute to `http.headers`. Change `headers = { ... }` to `http = { headers = { ... } }`; `CENTAUR_HEADERS` is unchanged.

Design and API notes: [docs/design.md](docs/design.md).

## Resources

- [`centaur_principal_role`](docs/resources/principal_role.md): assigns a role to a principal.
- [`centaur_principal_sandbox_access`](docs/resources/principal_sandbox_access.md): sandbox access settings of an existing principal.
- [`centaur_principal_secret_grant`](docs/resources/principal_secret_grant.md): grants a static secret to a principal.
- [`centaur_role`](docs/resources/role.md): a role.
- [`centaur_role_secret_grant`](docs/resources/role_secret_grant.md): grants a static secret to a role.
- [`centaur_static_secret`](docs/resources/static_secret.md): a credential the sandbox proxy injects into matching requests.

## Data sources

- [`centaur_principal`](docs/data-sources/principal.md): looks up a principal by OID or foreign_id.
- [`centaur_role`](docs/data-sources/role.md): looks up a role by OID or foreign_id.
- [`centaur_static_secret`](docs/data-sources/static_secret.md): reads a static secret's metadata, never its value.

## Development

```sh
make build test lint   # build, unit tests, golangci-lint
make generate          # regenerate docs/ from the schema and examples/
make testacc           # acceptance tests; needs CENTAUR_ENDPOINT and CENTAUR_API_KEY
```
