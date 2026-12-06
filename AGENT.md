# Agent instructions

OpenTofu-managed Scaleway project: one Go serverless function
(`amapola-distribution`) and a Data Orchestrator workflow that calls it.

## Conventions

- Each serverless function is its own Go module under `functions/<name>/`.
- Local Go is 1.27.4, but `go.mod` declares `go 1.26` for the Scaleway `go126`
  runtime. Do not bump it — the deployment build fails otherwise.
- `go.work` at the root includes the modules (gopls/VS Code need it).
- OpenTofu lives in `infra/`; run with `make` or `tofu -chdir=infra ...`.
- Commit only what the user asks. Deployments (`make apply`) are run by the
  user: this environment has no Scaleway credentials.

## API contract (`functions/amapola-distribution`)

- `GET /?date=YYYY-MM-DD` and `GET /YYYY-MM-DD`. With no `date`, "today" in
  `Europe/Paris` (DST-correct, resolved in Go — not in the DSL). Literal
  `today` is a 400.
- Only events with summary exactly `🍀 Distribution AMAPOLA` are returned;
  plain and `⚠️` variants are ignored. No event → 404; feed failure → 502.
- Only UTC `DTSTART`/`DTEND` and HTML `<ul><li>` descriptions are parsed;
  all-day/`TZID` events are skipped. Feed cached 5 min, stale-on-error fallback.
- Response keeps `all_day` (always false) for compatibility; `cancelled` and
  `double` were removed.

## Data Orchestrator workflow

- DSL: `infra/workflows/amapola-distribution.yaml`. The placeholders
  `__FUNCTION_ID__` / `__FUNCTION_REGION__` are replaced at plan time.
  DOR wants the bare function UUID; `scaleway_function.id` is `{region}/{uuid}`.
- DOR supports only `fr-par`; the workflow definition is created there even if
  functions would target another region.
- Open issue: creating the workflow currently returns `500 Internal error`
  from the API. The DSL was simplified to Scaleway's documented patterns (no
  workflow-level `output`, non-empty `catch.do`). A second opinion should not
  re-introduce those constructs or re-diagnose from scratch.

## Validation

- `make test`, `make vet`, `gofmt -l functions/`, `go test -race`.
- `rumdl check .` (the `rumdl` from `PATH`, never a project-local copy).
- `tofu -chdir=infra fmt && validate`, `tofu -chdir=infra plan -refresh=false`.
