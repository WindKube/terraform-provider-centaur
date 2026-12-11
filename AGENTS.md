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
- `github_token` canonicalises `replace_config` only when it is exactly `{proxy_value: GITHUB_TOKEN, match_headers: [Authorization]}` with `require` false or absent; any other key, even `match_body = false`, is a `422`. It fills the three default rules only when no rules are sent, so `rules = []` can't mean "none".
- Secret `PUT` replaces the whole document: omitted `source`, `rules` or `labels` are cleared. Role and principal `PUT`s keep omitted keys. Always send the full secret.

## Repo gotchas

- `pkg/` is a public Go API: `pkg/client` (the API client) and `pkg/centaurtest` (the Docker Console stack) are imported by [centaur-operator](https://github.com/WindKube/centaur-operator). Breaking changes to them need a minor version bump. A depguard rule keeps `github.com/hashicorp/*` and `internal/` out of `pkg/`; `pkg/client` stays standard-library only.

- `client.WithHeaders` (provider `http.headers`/`CENTAUR_HEADERS`, used for Cloudflare Access service tokens) is applied before the client's own `Authorization`, `Accept`, `User-Agent` and `Content-Type`, so it can never override them.
- net/http never sends a `Host` entry from `req.Header`; only `req.Host` reaches the wire. The provider rejects `Host` in `http.headers`; `http.host` (`client.WithHost`) sets `req.Host` and, for `https`, the TLS server name unless `WithHTTPClient` replaced the client.
- Labels come back as scalar JSON (numbers, booleans); decode them with `client.Labels`, not `map[string]string`.
- `make generate` runs tfplugindocs, which needs a Terraform binary and downloads one if none is on PATH; for a small schema change edit `docs/` by hand in tfplugindocs' format and let the CI `generate` job verify it.
- `make generate` (tfplugindocs) only rewrites the files it manages, so `docs/design.md` survives it and `make docs-validate` accepts it.
- Plan-time validation tests use `resource.UnitTest` with `PlanOnly` and a dummy provider config: `Configure` makes no request, and planning a new resource never calls the API.
- Write-only attributes (`value_wo`) are null in the plan and state; read them from `req.Config` in Create/Update.
- The API returns `[]` for both omitted and empty lists; map them back to whatever the plan or state had (`stringsList`) or empty lists flap against null.
- Acceptance tests (`TestAcc*`, `make testacc`) skip without `TF_ACC=1`. With `TF_ACC=1` and no `CENTAUR_ENDPOINT`, `TestMain` starts a real Console in Docker (`pkg/centaurtest`) and sets `CENTAUR_ENDPOINT`/`CENTAUR_API_KEY`; set both to use an existing Console instead. Use `testAccClient` to arrange state out of band, e.g. principals, which the provider never creates.
- Acceptance fixtures (`access_fixtures_test.go`) call `testAccSkip` first: they run before `resource.Test` gets the chance to skip without `TF_ACC`. Test principals are made with bearer `POST /principals` (`kind` defaults to `unknown`, default roles such as `infra` are assigned); the bearer API has no principal `DELETE`, so they outlive the test. Give everything a random `tfacc-*` foreign_id and use `resource.ParallelTest`.
- A step whose config fails validation must not be the last step: the post-test destroy reuses the last config.
- `centaur_principal_sandbox_access` fields are Optional+Computed with `UseStateForUnknown`: unset fields plan the refreshed value, so Console changes to them never show as drift and resending them is a no-op.

## Acceptance stack gotchas (`pkg/centaurtest`)

- The stack is api-rs (it serves the Console and `/api/v1`; iron-control runs in-process), Postgres with pgvector plus a second `console` database, and k3s. There is no separate Console image.
- api-rs exits at startup without a Kubernetes API that has the agent-sandbox `Sandbox` CRD. k3s runs with `--disable-agent`: only the API server, no kubelet, so it also works under rootless Docker. The CRD is vendored from the same Centaur tag.
- Without a workflow discovery service api-rs retries discovery forever and `/readyz` never returns 200, but the Console API works. The harness waits for the `workflow discovery failed at startup` log, which comes after the Console migration, admin bootstrap and the Kubernetes checks.
- `IRON_CONTROL_URL`, `IRON_CONTROL_PROXY_SYNC_URL` and `WORKFLOW_DISCOVERY_URL` are required but only reach sandboxes, so they are dummies.
- There is no API key seed. `CENTAUR_CONSOLE_INITIAL_USER_*` creates an admin on an empty DB; the harness signs in (`POST /login`) and creates a key on `POST /api/v1/console/api_keys`.
- Console pages and cookie-session writes answer only on `CENTAUR_CONSOLE_PUBLIC_URL`'s host and need that exact `Origin`, so the harness sends a fixed public `Host`/`Origin`. The bearer API ignores the host.
- API keys cannot reach `console.admin` routes (system settings, user approval, API clients).
- Pin: `centaurtest.CentaurVersion` (a release tag; images are published for `v*` tags). Bump with `make update-centaur VERSION=v...`, which also re-vendors the CRD and rewrites the tested version in the README alert.
- The CI golangci-lint version is pinned in the workflow; locally run the same one (`mise x golangci-lint@2.15.0 -- golangci-lint run` if the shim has no version).

## CI and releases

- GitHub-hosted runners only (`ubuntu-latest`); never Blacksmith. Actions are pinned by commit SHA.
- Releases: Release Drafter keeps a draft (`v$RESOLVED_VERSION`) up to date on every push to `main`. Publishing that draft creates the tag and fires `release.yml`, which runs GoReleaser against the tag and uploads signed assets to the existing release (`release.mode: keep-existing`, so the drafted notes stay).
- Release Drafter v7 uses `categories[].when` (labels or conventional PR titles), not v5/v6 `labels:`/`version-resolver:`. Conventional PR titles (`feat:`, `fix:`, `docs:`, `feat!:`) categorise and bump the version without labels; `skip-changelog` hides a PR.
- v7 `change-template` variables are `$TITLE`, `$NUMBER`, `$AUTHOR`, `$AUTHORS`; unknown names such as `$CHANGE_TITLE` render literally. `$AUTHORS` also mentions commit co-authors (`@claude`), so the template uses `@$AUTHOR`. Preview a draft from a branch with `gh workflow run release-drafter.yml --ref <branch> -f from=v0.1.0 -f dry-run=true`; the config is read from that branch.
- Signing needs repo/org secrets `GPG_PRIVATE_KEY` and `PASSPHRASE` (same as the sibling providers). The `acceptance` job is a placeholder that runs `make testacc` once a Console is available.
