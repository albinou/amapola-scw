# Agent instructions

OpenTofu-managed Scaleway project: two Go serverless functions
(`amapola-events` and the private `amapola-sendmail`) and a Data
Orchestrator workflow that calls the events one.

## Conventions

- Each serverless function is its own Go module under `functions/<name>/`.
- Local Go is 1.27.4, but `go.mod` declares `go 1.26` for the Scaleway `go126`
  runtime. Do not bump it — the deployment build fails otherwise.
- `go.work` at the root includes the modules (gopls/VS Code need it).
- OpenTofu lives in `infra/`; run with `make` or `tofu -chdir=infra ...`.
- **Non-public values live in `infra/terraform.tfvars`** (gitignored, never
  commit it; see `terraform.tfvars.example`): `project_id`, `amapola_email`,
  `calendar_url`, and `smtp_password`. They have **no
  defaults** in `variables.tf`, so a plan fails loudly if the file is missing.
  Never hardcode them (or any email address or calendar URL) in variables, the
  README, the workflow DSL or commit messages. Do not rename `amapola_email`
  without updating `infra/main.tf` (SMTP_USER env, `__SENDMAIL_FROM__`,
  `calendar_url` variable) and this file.
- The email recipient is **not** a Terraform variable: the Data Orchestrator
  workflow takes it as a run-time `email_recipient` input (each manual run must
  pass `{"email_recipient": "..."}` — console "Run" dialog or API). Keep it
  out of tfvars and never bake it into the DSL.
- `amapola-events` has **no compiled-in default calendar**. The feed URL
  (`CALENDAR_URL`) is provided via the `calendar_url` variable in
  `infra/terraform.tfvars` (gitignored) and injected as an env var; local runs
  must export `CALENDAR_URL` or the function answers 502. Never put a Google
  Calendar URL (or any calendar link) in the repo, README, DSL or commit
  messages — the URL embeds the account address.
- Commit only what the user asks. Deployments (`make apply`) are run by the
  user: this environment has no Scaleway credentials.

## API contract (`functions/amapola-events`)

- One `date` param (or the path) accepts a single date `YYYY-MM-DD`, an
  inclusive range `YYYY-MM-DD/YYYY-MM-DD` (`from ≤ to`, reversed → 400), or a
  keyword. Keywords, resolved in Go in `Europe/Paris` (DST-correct, never in
  the DSL): `today`, `tomorrow`, `this-week` (Monday→Sunday, weeks start
  Monday), `next-week`, `this-month`. With no `date` at all, "today" is used.
  Unknown values → 400 (see `errInvalidPeriod`); `today` is **not** a 400.
- Returns **every event** of the period, ordered by start time (all-day first
  at midnight UTC); each event carries a `type` inferred from its SUMMARY and
  a `date_fr` — the local event date in French ("mercredi 9 décembre", "1er"
  for the 1st), computed by `frenchDate` in `frenchdate.go` (Go, not DSL).
  A valid period **always returns 200**, even with `{"events": []}` — there is
  no 404 anymore (the workflow relies on this). Feed failure → 502.
- Response shape: a single day → `{"date": ..., "timezone": ..., "events"};
  a multi-day period → `{"from": ..., "to": ..., "timezone": ..., "events"}`
  (`date`/`from`/`to` are `omitempty` in `calendarResponse`). Matching is by
  event start date in the timezone falling within `[from, to]`.
- Event types are `distribution`, `apéro`, `visite`, `atelier`, `other`,
  inferred by keyword match on the lowercased SUMMARY, in this order:
  contains `distribution` → `distribution` (this INCLUDES cancellations like
  `⚠️ Pas de distribution AMAPOLA` — a cancellation is a distribution-class
  event whose email differs only by the `canceled` flag); contains `apéro`
  → `apéro`; contains `visite` → `visite`; contains `atelier` → `atelier`;
  whole word `pot` (`\bpot\b`, case-insensitive) → `apéro` ("Potager"/"pote"
  must NOT match); else `other`. See `eventType` in `handler.go`.
- Every event carries a `canceled` boolean: `true` for a cancellation notice
  (`⚠️ Pas de distribution`), `false` otherwise — see `isCancellation` in
  `handler.go`. Distribution-class events also carry `title`: `🍀
  Distribution` for a real one, `⚠️ Pas de distribution` for a cancellation
  (no "AMAPOLA" suffix) — see `eventTitle` in `handler.go`. The workflow
  branches on `canceled` and renders `title` + `du` (real) or `ce`
  (canceled) + `date_fr`.
- Timed events use UTC `DTSTART`/`DTEND`; all-day (`VALUE=DATE`) events are
  parsed as midnight UTC with `all_day: true` and date-only `start`/`end`.
  `TZID` events are skipped (unparseable DTSTART) without failing the feed.
  HTML `<ul><li>` descriptions are parsed; plain text is not. Feed cached
  5 min, stale-on-error fallback.
- Response keeps `all_day`; `cancelled` and `double` were removed.

## Data Orchestrator workflow

- DSL: `infra/workflows/amapola-events.yaml`. The placeholders
  `__FUNCTION_ID__` / `__FUNCTION_REGION__` (events),
  `__SENDMAIL_FUNCTION_ID__` / `__SENDMAIL_FUNCTION_REGION__` (sendmail), and
  `__SENDMAIL_FROM__` (`var.amapola_email`) are replaced at plan time. DOR
  wants the bare function UUID; `scaleway_function.id` is `{region}/{uuid}`.
- The email recipient is a **run-time input**, not a plan-time placeholder: the
  workflow declares an `input` schema requiring `email_recipient` (passed as
  `{"email_recipient": "..."}` on each manual run — console "Run" dialog or
  API). `getEvents` merges its output (`output.as: '${ $input + . }'`) so the input
  survives the call; both email tasks send to `${ .email_recipient }`.
- Current state (v2.8.0): fetch this week's events (`?date=this-week`; the
  function always returns 200, even with `{events: []}` — **no 404 to
  catch**), filter to `type == "distribution"` with jq
  `map(select(.type == "distribution"))`. If there is none, the workflow goes
  straight to `done` — **no email at all**. Otherwise a `routeCancellation`
  switch branches on the **first distribution's `canceled`** value (computed
  by `isCancellation` in `handler.go`) and emails the run-time `email_recipient`
  input through the private `amapola-sendmail` (auth is automatic, same
  project):
  - `canceled == false` → `sendDistributionEmail`, built from the **first
    distribution of the week** via whole-value `${ }` expressions — since a
    range response has no top-level `date`, the subject renders that event's
    `title` + `" du "` + `date_fr` ("🍀 Distribution du mercredi 9
    décembre"), and the body renders that same `date_fr` (the French date,
    computed by `frenchDate` in `frenchdate.go`) between the event's start and
    end times (`entre 18h45 et 20h00`, `h`-format via small jq slicing) at the
    hard-coded "à la Maison de l'Environnement", then its panier items.
  - `canceled == true` → `sendCancellationEmail`: subject
    `title` + `" ce "` + `date_fr` ("⚠️ Pas de distribution ce mercredi
    30 décembre"), body a static `Aucune distribution prévue cette
    semaine.` — **no "Rendez-vous…" line**. Each
  email task uses task-level `output.as` (`${ $input + { email: . } }`) so the
  events response (`from`/`to`/`timezone`/`events`) is preserved and recorded
  next to the mail result; both terminate on a `done` marker.
- DOR supports only `fr-par`; the workflow definition is created there even if
  functions would target another region.
- Open issue: creating the workflow currently returns `500 Internal error`
  from the API. The DSL was simplified to Scaleway's documented patterns and
  the former 404 `catch` removed (the function now always returns 200). A
  second opinion should not
  re-introduce those constructs or re-diagnose from scratch.
- Learned quirk: the DOR runtime does **not** resolve flow-directive keywords
  (`then: end` → `flow directive target 'end' not found`, 500). A `then` value
  must name a real task; terminate flows with a small `set` task (e.g. `done`).
- Learned quirk: DOR's strict expression mode evaluates a value only when the
  **whole** string is a `${ ... }` expression. An embedded expression inside
  a larger string is passed through literally (observed in a real email).
  Compose interpolated strings whole in jq — see the workflow `subject`, which
  is built entirely in one `${ }` expression (`infra/workflows/amapola-events.yaml`).
  This applies to `output.as` too: a bare `as: '$input + .'` came through as
  the literal string (breaking the next task), so `as` must also be a whole
  `${ ... }` expression (`as: '${ $input + . }'`).

## API contract (`functions/amapola-sendmail`)

- `POST /` with JSON `{from, to, subject, body}` sends one email via regular
  Gmail SMTP (`smtp.gmail.com:587`, STARTTLS, PLAIN auth) and returns 200 on
  acceptance. `to` accepts a string or array. Response `{"status":"ok"}`.
- 400 on validation (missing/`mail.ParseAddress`-invalid from/to, empty
  subject/body, CR/LF in any header field, unknown JSON field, body > 1 MiB);
  502 on SMTP refusal/failure; 500 only when `SMTP_USER`/`SMTP_PASSWORD` unset.
  `GET /healthz` → 200, `OPTIONS` → 204.
- Gmail requires `from` == the authenticated account (or a verified alias).
- Infra: `privacy = "private"` hardcoded per-function in `infra/main.tf`.
  `SMTP_PASSWORD` from `var.smtp_password` goes through
  `secret_environment_variables` (write-only), never plain
  `environment_variables`. No IAM client credential is provisioned: Data
  Orchestrator's `serverless_function` call authenticates automatically as long
  as workflow and function share a project. Never put credentials in plain env
  vars or the README.
- Tests use an in-process fake SMTP server: no real credentials or network.

## Validation

- `make test`, `make vet`, `gofmt -l functions/`, `go test -race`.
- `make dsl-validate` (run by `make validate` / `plan` / `apply`): validates
  every `infra/workflows/*.yaml` against the vendored Open Workflow Spec 1.0.3
  schema (`infra/workflows/schema/workflow-1.0.3.json`) via
  `infra/scripts/dsl-validate.py`. Needs `python3` + `pyyaml` + `jsonschema`.
  This is the guard that catches structural DSL errors before `apply` — the
  `getEvents` task was a nested list (array) instead of a task object, the
  cause of the API's `cannot unmarshal array into Go value of type
  map[string]interface {}`.
- `rumdl check .` (the `rumdl` from `PATH`, never a project-local copy).
- `tofu -chdir=infra fmt && validate`, `tofu -chdir=infra plan -refresh=false`.
