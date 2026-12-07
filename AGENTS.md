# AGENTS.md

`docs/design.md` is the contract for schemas, IDs and API behaviour. Read it before adding a resource.

## Centaur API gotchas

- There is no OpenAPI spec. The source of truth is upstream `services/console/docs/API.md` plus the Rust handlers in `crates/centaur-api-server/src/console/areas/` and request types in `crates/centaur-console-db/src/areas/`.
- `PUT /<collection>/{foreign_id}` is an upsert and creates missing records; `PUT /<collection>/{oid}` only updates. Use the OID when a write must not create anything (principals especially).
- Grants take OIDs only. A foreign_id in `role_id`/`static_secret_id` is a `404`, not a lookup.
- `POST /grants` and `POST /principals/{id}/roles` are idempotent and silently adopt an existing grant/assignment.
- Resource Create must look the object up first and fail with "already exists, import it"; never let an upsert or idempotent `POST` adopt a Console-made object. Update and Delete go by OID.
- A bearer `PUT` of a `control_plane` secret must resend `source.secret`; only the Console UI's PATCH keeps the stored value.
- `kind = "github_token"` makes the server fill `replace_config` and three host rules when omitted, and reject anything else. Plan the same defaults or the resource drifts.
- api-rs rewrites the `infra` role's `name`/`labels` on every start and owns secrets with foreign_ids `infra-*`. Don't manage those from Terraform.
- Principal responses fold `centaur.sandbox_repo_cache` into `labels` and omit `kind`.
- Secret `PUT` replaces the whole document: omitted `source`, `rules` or `labels` are cleared. Role and principal `PUT`s keep omitted keys. Always send the full secret.

## Repo gotchas

- Labels come back as scalar JSON (numbers, booleans); decode them with `client.Labels`, not `map[string]string`.
- `make generate` (tfplugindocs) only rewrites the files it manages, so `docs/design.md` survives it and `make docs-validate` accepts it.
- Acceptance tests (`TestAcc*`, `make testacc`) skip without `TF_ACC=1` and need `CENTAUR_ENDPOINT` plus an admin `CENTAUR_API_KEY`. Use `testAccClient` to arrange state out of band, e.g. principals, which the provider never creates.
- The CI golangci-lint version is pinned in the workflow; locally run the same one (`mise x golangci-lint@2.15.0 -- golangci-lint run` if the shim has no version).
