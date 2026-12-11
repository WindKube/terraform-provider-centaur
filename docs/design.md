# terraform-provider-centaur design

Manages [Centaur](https://github.com/paradigmxyz/centaur) secret permissioning through the Console bearer API (`/api/v1`). Plugin Framework, protocol 6.

## Baseline

Verified against Centaur `main` at `c9c4081` (2026-12-07), which is Helm chart `centaur-0.1.242`; the newest app release tag is `v2026.12.4` and the endpoints below did not change between the two. Sources read:

- `services/console/docs/API.md`: the API reference (no OpenAPI spec exists).
- `crates/centaur-api-server/src/console/areas/{secrets,principals}.rs`: routes and handlers.
- `crates/centaur-console-db/src/areas/secrets/document.rs`, `.../principals/{request,write,read}.rs`: request types, validation, response payloads.
- `crates/centaur-perms/src/console_api.rs`: upstream's own Rust client.
- `crates/centaur-iron-control/src/registry.rs`, `crates/centaur-api-server/src/args.rs`: what api-rs writes on its own.

Compatibility stance: upstream moves daily and has no API versioning beyond `/api/v1`. The provider pins one chart version as its tested baseline (acceptance tests run against it), states it in the README, and moves it deliberately. The client decodes responses leniently (unknown fields ignored) and sends only the fields the provider manages, so additive upstream changes don't break it.

## API surface

Auth: `Authorization: Bearer iak_<64 hex>`. The key's owner must be an active Console admin (`401` otherwise, `403` for a non-admin). Keys are created on the Console's API Keys page or via `POST /api/v1/api_keys`.

Envelope: request bodies are `{"data": {...}}`; single responses `{"data": {...}}`; lists `{"data": [...], "meta": {page, limit, total, total_pages}}` with `page` (default 1) and `limit` (default 50, max 200) and optional `labels[k]=v` filters.

Errors: `{"error": {"message": "...", "details": {"field": ["msg"]}}}`. `400` bad envelope/query, `401`/`403` auth, `404` missing, `422` validation (`details` keyed by field, `base` for cross-field).

IDs: server-assigned OIDs with a type prefix (`ssr_` static secret, `prn_` principal, `role_` role, `grant_` grant, and `gas_`, `gid_`, `aas_`, `ots_`, `pgs_`, `hms_`, `sks_`, `bcr_` for other secret kinds). `foreign_id` is a caller-chosen, globally unique (per type), URL-safe (`A-Za-z0-9-._~`) key that may not start with the type's OID prefix. It is immutable after create.

| Object | Endpoints | Notes |
|---|---|---|
| Static secret | `GET /static_secrets/{oid}`, `GET /static_secrets/lookup/{foreign_id}`, `PUT /static_secrets/{oid\|foreign_id}`, `DELETE /static_secrets/{oid}`, `GET /static_secrets` | `PUT` by foreign_id is an upsert (`201` created, `200` updated); by OID it updates or `404`s. Delete cascades the secret's grants. |
| Role | `GET /roles/{oid}`, `GET /roles/lookup/{foreign_id}`, `PUT /roles/{oid\|foreign_id}`, `DELETE /roles/{oid}`, `GET /roles/{oid}/grants` | Same upsert rule. Delete cascades grants and assignments. |
| Principal | `GET /principals/{oid}`, `GET /principals/lookup/{foreign_id}`, `PUT /principals/{oid\|foreign_id}`, `GET /principals/{oid}/grants`, `GET /principals/{oid}/effective_config` | No bearer `DELETE`. `PUT` by foreign_id **creates** a missing principal. |
| Role assignment | `GET\|POST /principals/{oid}/roles`, `DELETE /principals/{oid}/roles/{role_oid}` | `POST {"role_id"}` is idempotent (`201` new, `200` existing). Unassign `404`s when not assigned. |
| Grant | `POST /grants`, `GET /grants/{oid}`, `DELETE /grants/{oid}` | Body: exactly one of `principal_id`/`role_id` plus exactly one `<kind>_secret_id`, all OIDs (foreign_ids are rejected as `404`). Create is idempotent per (grantee, secret): an existing grant is returned. No update. |

Static secret payload (request and response, response adds `id`, `created_at`, `updated_at`, and `position` per rule):

```json
{
  "foreign_id": "github-token", "name": "...", "description": "...", "labels": {},
  "kind": "custom | github_token",
  "inject_config": {"header": "...", "query_param": "...", "formatter": "Bearer {{ .Value }}"},
  "replace_config": {"proxy_value": "...", "match_headers": [], "match_body": false, "match_path": false, "match_query": false, "require": true},
  "source": {"source_type": "env", "config": {"var": "GITHUB_TOKEN"}, "secret": "<control_plane only, write-only>"},
  "rules": [{"host": "api.github.com", "cidr": null, "http_methods": [], "paths": []}]
}
```

- Exactly one of `inject_config` / `replace_config`; `inject_config` takes exactly one of `header` / `query_param`.
- `source_type` ∈ `env` (`var`), `aws_sm` (`secret_id`, `region`), `aws_ssm` (`name`, `region`, `with_decryption`), `1password` (`secret_ref`, `token_env`), `1password_connect` (`secret_ref`, `host_env`, `token_env`), `control_plane` (no config), `token_broker` (`credential_id`). Every type also accepts `json_key` and `ttl`. Unknown keys are `422`.
- Config values are stored as given (no type checks). The Console form sends the reference key, `region` and `json_key` as strings; upstream's proxy model types `ttl` as a duration string; `with_decryption` is a boolean.
- Rules: exactly one of `host` / `cidr`; `http_methods` ⊂ `GET HEAD POST PUT PATCH DELETE OPTIONS CONNECT *`; `paths` start with `/`. Order is significant (`position`).
- `PUT` replaces the whole document (`write.rs` `replace_nested` deletes and reinserts the source and rules; `Document::from_payload` defaults omitted `labels` to `{}`). An omitted `source`, `rules` or `labels` is cleared, not kept. Changing `source_type` is a plain replacement of the source row, so it works in place.
- `kind = "github_token"` (the UI calls it "profile"): the server fills `replace_config = {proxy_value: GITHUB_TOKEN, match_headers: [Authorization], require: false}` and rules `api.github.com`, `github.com`, `api.githubcopilot.com` when they're omitted, and rejects anything else (no inject, rules only on those hosts, no cidr/methods/paths).
- `control_plane`: `secret` is required on every bearer `PUT` (only the Console UI's PATCH retains the stored value), is never returned, and is rejected for other source types.

Principal sandbox access fields (on the principal record, written with `PUT /principals/{oid}`): `sandbox_repo_cache` (`none`/`public`/`all`), `sandbox_observability_enabled`, `sandbox_sessions_read_enabled`, `sandbox_workflows_read_enabled`, `sandbox_workflows_write_enabled`. Omitted keys keep their stored value. New principals get the Console's system-setting defaults.

### What Centaur writes on its own

- api-rs upserts the `infra` role on every start (`name = "Infra"`, `labels = {"managed-by": "centaur"}`) and, with infra secret sync on, upserts static and other secrets with foreign_ids `infra-<slug>` and grants them to `infra`. It never prunes. Terraform must not manage those foreign_ids, and should not set `name`/`labels` on `infra`.
- Principals (`slack-channel-[<team>-]<channel>`, `slack-user-<team>-<user>`, workflow principals, ...) are created on first use and get the default role (`infra`) only at creation.
- The bearer principal payload folds `centaur.sandbox_repo_cache` into `labels`.

## Provider configuration

| Attribute | Type | Notes |
|---|---|---|
| `endpoint` | string, optional | Console base URL, e.g. `https://console.example.com`. Env `CENTAUR_ENDPOINT`. The client appends `/api/v1`. |
| `api_key` | string, optional, sensitive | Env `CENTAUR_API_KEY`. |
| `http.headers` | map(string), optional, sensitive | Extra headers on every request (e.g. Cloudflare Access service token). Env `CENTAUR_HEADERS` (JSON object). Can't override `Authorization`, `Accept`, `User-Agent`, `Content-Type`. A `Host` key is an error: net/http never sends it. |
| `http.host` | string, optional | Sets `req.Host`; TCP still goes to `endpoint`. For `https` also the TLS server name. Env `CENTAUR_HOST_HEADER`. For testing. |

Both must resolve to a value (config wins over env); otherwise `Configure` errors. Unknown values during plan are tolerated (the client is built at apply).

## Resources

Conventions for all resources: `id` is computed with `UseStateForUnknown`; references to other objects take OIDs (`centaur_role.x.id`, `data.centaur_principal.x.id`); `404` on read removes the resource from state; every resource supports `terraform import` and `import {}` blocks.

Create never adopts an existing object. The API's upserts and idempotent `POST`s would silently take over a Console-made secret, the `infra` role or an existing grant, and the next destroy would delete it. So every Create first looks the object up (`GET .../lookup/{foreign_id}`, or the grantee's grant/role list) and fails with "already exists, import it" if found; only on `404` does it write. Update and Delete always address the object by OID. The lookup-then-write race is accepted: the window is one request, and losing it means adopting what another writer created a moment earlier.

### `centaur_static_secret`

| Attribute | Type | Mode | Notes |
|---|---|---|---|
| `id` | string | computed | `ssr_...` |
| `foreign_id` | string | required, ForceNew | Validated URL-safe, not `ssr_`-prefixed, and not `infra-`-prefixed (api-rs owns and rewrites those). |
| `name`, `description` | string | optional | |
| `labels` | map(string) | optional, computed | Defaults to `{}`. |
| `kind` | string | optional, computed | `custom` (default) or `github_token`. |
| `inject_config` | object | optional | `header`, `query_param` (exactly one), `formatter`. Conflicts with `replace_config`. |
| `replace_config` | object | optional, computed | `proxy_value` (required), `match_headers` list(string), `match_body`, `match_path`, `match_query`, `require` bool. `require` is also computed: `github_token` stores `false` when it is unset. |
| `source` | object | required | See below. |
| `rules` | list(object) | optional, computed | `host`, `cidr`, `http_methods` list(string), `paths` list(string). Ordered. |

`source` is typed per backend instead of a free-form map:

| Attribute | Type | Allowed for |
|---|---|---|
| `type` | string, required | `env`, `aws_sm`, `aws_ssm`, `1password`, `1password_connect`, `control_plane`, `token_broker`. Updatable in place. |
| `var` | string | `env` (required) |
| `secret_id` | string | `aws_sm` (required) |
| `name` | string | `aws_ssm` (required) |
| `region` | string | `aws_sm`, `aws_ssm` |
| `with_decryption` | bool | `aws_ssm` |
| `secret_ref` | string | `1password`, `1password_connect` (required) |
| `token_env` | string | `1password`, `1password_connect` |
| `host_env` | string | `1password_connect` |
| `credential_id` | string | `token_broker` (required): `bcr_...` or broker credential foreign_id |
| `json_key`, `ttl` | string | all except `control_plane` |
| `value` | string, sensitive | `control_plane` |
| `value_wo` | string, write-only | `control_plane` |
| `value_wo_version` | number | `control_plane`, with `value_wo` |

- Create: lookup, then `PUT /static_secrets/{foreign_id}`. Update: `PUT /static_secrets/{id}`. Both send the full document (always including `source`, `rules` and `labels`, since omitted keys are cleared). Read: `GET /static_secrets/{id}`.
- `ValidateConfig` mirrors the server's rules (one of inject/replace, host xor cidr, method enum, `github_token` confinement, `value*` only with `control_plane`) so mistakes fail at plan time. `ModifyPlan` resolves `replace_config` and `rules` from config and fills the `github_token` defaults when they're unset (and `require = false` when only that is unset), so the plan matches what the server stores and nothing is left `(known after apply)`.
- Secret values: only `control_plane` carries one. `value_wo` (Terraform ≥ 1.11) is the recommended form: it is read from config on every apply and never stored; bump `value_wo_version` to push a new value. `value` is the fallback for older Terraform/OpenTofu and lands in state (sensitive). They conflict; exactly one is required for `control_plane`. Because every bearer `PUT` must resend the secret, any update of a `control_plane` secret sends the configured value.
- Drift: the API never returns the value, so value drift is undetectable; everything else is compared on read. Empty and null lists (`http_methods`, `paths`, `match_headers`) are normalised so they don't flap.
- Import ID: OID or foreign_id. An imported `control_plane` secret needs `value`/`value_wo` in config before its next update.

### `centaur_role`

| Attribute | Type | Mode | Notes |
|---|---|---|---|
| `id` | string | computed | `role_...` |
| `foreign_id` | string | required, ForceNew | Validated URL-safe and not `role_`-prefixed. |
| `name` | string | optional | Always sent; removing it clears the name. |
| `labels` | map(string) | optional | Always sent (`{}` when unset), so removing labels clears them. Read keeps unset labels null when the server returns `{}`. |

- Create: lookup, then `PUT /roles/{foreign_id}`. Update: `PUT /roles/{id}`. Delete: `DELETE /roles/{id}` (cascades its grants and assignments).
- Import ID: OID or foreign_id. Reference `infra` with `data "centaur_role"`, not this resource: api-rs rewrites its name and labels on every restart, and destroying it drops every principal's default access. If it is imported anyway, it needs `name = "Infra"`, `labels = { managed-by = "centaur" }` and `prevent_destroy`.
- `slack_channel_permissions` is left out of v1; omitting the key in a `PUT` leaves it untouched.

### `centaur_role_secret_grant` and `centaur_principal_secret_grant`

| Attribute | Type | Mode | Notes |
|---|---|---|---|
| `id` | string | computed | `grant_...` |
| `role_id` / `principal_id` | string | required, ForceNew | Grantee OID. |
| `secret_id` | string | required, ForceNew | Secret OID. The grant key (`static_secret_id`, `gcp_auth_secret_id`, ...) is derived from the prefix, so non-static kinds work once they have resources. v1 validates `ssr_` only. |

- Create: `GET /roles/{id}/grants` (or `/principals/{id}/grants`); an existing grant for the pair fails with "import it"; otherwise `POST /grants`. Read: `GET /grants/{id}`. Delete: `DELETE /grants/{id}`, `404` ignored.
- Two resources rather than one `centaur_grant` keep each grantee's required attribute explicit in the schema.
- Because Create refuses an existing grant, two Terraform resources can't share one. A grant made in the Console UI must be imported before Terraform manages it.
- Import ID: `grant_...`, or `<grantee>/<secret>` where each part is an OID or foreign_id (resolved via lookup, then `GET /roles/{id}/grants` or `/principals/{id}/grants`).

### `centaur_principal_role`

| Attribute | Type | Mode | Notes |
|---|---|---|---|
| `id` | string | computed | `<principal_oid>/<role_oid>` |
| `principal_id` | string | required, ForceNew | Principal OID. |
| `role_id` | string | required, ForceNew | Role OID. |

- Create: `GET /principals/{p}/roles`; an existing assignment fails with "import it" (every new principal already holds `infra`); otherwise `POST /principals/{p}/roles`. Read: `GET /principals/{p}/roles`, absent role removes it from state. Delete: `DELETE /principals/{p}/roles/{r}`, `404` ignored.
- Import ID: `<principal>/<role>`, each an OID or foreign_id.
- Removing the default `infra` assignment is permanent: defaults are only applied when a principal is created.

### `centaur_principal_sandbox_access`

| Attribute | Type | Mode | Notes |
|---|---|---|---|
| `id` | string | computed | Same as `principal_id`. |
| `principal_id` | string | required, ForceNew | Principal OID. |
| `repo_cache` | string | optional, computed | `none`, `public`, `all`. |
| `observability_enabled` | bool | optional, computed | |
| `sessions_read_enabled` | bool | optional, computed | |
| `workflows_read_enabled` | bool | optional, computed | |
| `workflows_write_enabled` | bool | optional, computed | |

- A settings resource over five fields of an existing principal. Create/update: `PUT /principals/{oid}` with only the configured fields, always by OID so a typo `404`s instead of creating a principal. Read: `GET /principals/{oid}`.
- Destroy only removes it from state and leaves the principal's values as they are: the bearer API can't read the Console defaults (system settings are console-only), so there is nothing reliable to reset to. The resource docs say so.
- Import ID: principal OID or foreign_id.

No `centaur_principal` resource: principals are created by Centaur when first used, and a `PUT` by foreign_id would create placeholder principals with a guessed `kind`.

## Data sources

All take exactly one of `id` / `foreign_id` and fail with a clear error on `404`.

| Name | Reads | Computed attributes |
|---|---|---|
| `centaur_principal` | `GET /principals/{oid}` or `/principals/lookup/{foreign_id}` | `name`, `labels` (without the folded-in `centaur.sandbox_repo_cache`, which is `repo_cache`), the five sandbox fields (named as in `centaur_principal_sandbox_access`), `role_ids` (set, from `/principals/{oid}/roles`) |
| `centaur_role` | `GET /roles/{oid}` or `/roles/lookup/{foreign_id}` | `name`, `labels` |
| `centaur_static_secret` | `GET /static_secrets/{oid}` or `/lookup/{foreign_id}` | Everything in the resource except `value*`. |

## Example: GitHub token for `infra`

```hcl
data "centaur_role" "infra" {
  foreign_id = "infra"
}

resource "centaur_static_secret" "github_token" {
  foreign_id = "github-token"
  name       = "GitHub token"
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
    { host = "github.com" },
  ]
}

resource "centaur_role_secret_grant" "infra_github_token" {
  role_id   = data.centaur_role.infra.id
  secret_id = centaur_static_secret.github_token.id
}
```

`replace_config` and `rules` may be omitted for `github_token`; the provider then plans the server defaults (which add `api.githubcopilot.com`). The foreign_id must not be `infra-*`, which api-rs owns.

## Client

`pkg/client`: a hand-written, typed client, standard library only. `New(endpoint, apiKey, ...Option)` (`WithHTTPClient`, `WithUserAgent`, `WithHeaders`), one method per endpoint above, `{"data"}` envelope handling, pagination to exhaustion with `limit=200`, and `*APIError{Status, Message, Details}` with `IsNotFound(err)`. Path segments are escaped. Unit tests use `httptest` and assert method, path, auth header, body and error decoding.

`pkg/` is a public Go API: [centaur-operator](https://github.com/WindKube/centaur-operator) imports `pkg/client` and `pkg/centaurtest` (the Docker Console stack behind the acceptance tests) instead of copying them. Nothing under `pkg/` may import Terraform packages or `internal/`. Breaking changes to `pkg/` need a minor version bump.

## Testing

- Unit: client against `httptest`; schema/validator tests in the provider package.
- Acceptance: `TF_ACC=1` with `CENTAUR_ENDPOINT` and `CENTAUR_API_KEY` against a real Console at the baseline chart version. `make testacc` and the CI `acceptance` job are the hook; standing up the Console (kind + chart, or the upstream e2e compose stack) is owned by the e2e work. Tests use random `tfacc-*` foreign_ids and principals created up front with `PUT /principals/{foreign_id}` from test setup, never from the provider.

## Settled questions

Answered from upstream source at the baseline commit.

1. A bearer `PUT` that omits `source` clears it: the write replaces the whole document (`replace_nested`). The provider always sends `source`, `rules` and `labels`. Roles and principals differ: their drafts only apply keys that are present, so omitted keys are kept.
2. `source.config` is typed per backend (see `source` above): strings everywhere, `with_decryption` a bool, `ttl` a duration string, matching the Console form and upstream's proxy model.
3. `source.type` can change in place; the source row is deleted and reinserted on every write. No `RequiresReplace`.
4. Destroying `centaur_principal_sandbox_access` only removes it from state; the bearer API can't read the Console defaults.
5. Out of v0.1.0: Slack channel permissions on roles/principals and the other secret kinds (GCP, AWS, OAuth, PG DSN, HMAC, SSH). The grant resources already derive the grant key from the secret OID prefix, so adding them later is additive.
6. Bearer principal responses have no `kind`, so `data.centaur_principal` doesn't expose it.
