# AMAPOLA Scaleway functions

Serverless functions for the AMAPOLA calendar, deployed on Scaleway with
OpenTofu.

- `amapola-events` takes a date and returns **every event** of that day, each
  with an inferred `type` (`distribution`, `apéro`, `visite`, `atelier`,
  `other`), from the AMAPOLA public Google Calendar feed. The feed URL lives
  only in `infra/terraform.tfvars` (`calendar_url`, gitignored) and is injected
  as the `CALENDAR_URL` environment variable — no calendar link appears in the
  repository.
- `amapola-sendmail` sends one email through regular Gmail SMTP. It is
  **private** and takes `from`, `to`, `subject` and `body` in a JSON POST body.

## Go version

The code is developed and tested locally with **Go 1.27.4**. Scaleway
Functions' newest Go runtime is `go126` (Go 1.26), so the module declares
`go 1.26` in `go.mod`. Using `go 1.27.4` in `go.mod` makes the Scaleway build
fail with a Go version mismatch. If you need Go 1.27.4 at runtime, deploy the
same code as a Serverless Container instead.

## Layout

```text
functions/
├── amapola-events/
│   ├── go.mod
│   ├── handler.go          # HTTP handler, routing, cache, event types
│   ├── ics.go              # iCalendar parser (timed + all-day)
│   ├── text.go             # HTML <li> description → []string
│   ├── cmd/dev/main.go     # local server (not deployed)
│   └── testdata/sample.ics # test fixture
└── amapola-sendmail/
    ├── go.mod
    ├── handler.go          # HTTP handler, JSON validation, SMTP client
    ├── cmd/dev/main.go     # local server (not deployed)
    └── handler_test.go     # tests against an in-process fake SMTP server
infra/
├── versions.tf
├── main.tf                 # namespace, zip archives, functions, workflow, IAM
├── variables.tf
├── outputs.tf
├── scripts/
│   └── dsl-validate.py     # validates the Data Orchestrator DSL
└── workflows/
    ├── amapola-events.yaml # Data Orchestrator DSL
    └── schema/             # vendored Open Workflow Specification 1.0.3
```

Each function is its own Go module under `functions/`. The zip uploaded to
Scaleway contains the module root, with `cmd/`, `testdata/` and `*_test.go`
excluded.

## API

### `GET /?date=<date | range | keyword>`

The period is interpreted in `Europe/Paris` and always returns every event of
the period, ordered by start time (all-day days first, then earliest first).
The `date` parameter — or the path form — accepts three kinds of values:

| Form | Example | Returned period |
| ---- | ------- | --------------- |
| Single date | `?date=2026-12-02`, `GET /2026-12-02` | that day |
| Inclusive range | `?date=2026-12-02/2026-12-13`, `GET /2026-12-02/2026-12-13` | both days included, `from ≤ to` (reversed → 400) |
| Keyword | `?date=this-week`, `GET /next-week` | see below |

If `date` is omitted (or the path is `/`), **today** in Paris is used.
Keywords are resolved in Go in `Europe/Paris` (DST-correct), never in the DSL:

| Keyword | Period |
| ------- | ------ |
| `today` | today |
| `tomorrow` | tomorrow |
| `this-week` | the current Monday→Sunday (weeks start Monday) |
| `next-week` | the following Monday→Sunday |
| `this-month` | the 1st → last day of the current month |

#### 200 — events of a single day (all types)

```json
{
  "date": "2026-12-02",
  "timezone": "Europe/Paris",
  "events": [
    {
      "uid": "30cku4896aoa3gsdeoa1ak7g0s@google.com",
      "summary": "🍀 Distribution AMAPOLA",
      "type": "distribution",
      "title": "🍀 Distribution",
      "canceled": false,
      "start": "2026-12-02T18:45:00+01:00",
      "end": "2026-12-02T20:00:00+01:00",
      "all_day": false,
      "date_fr": "mercredi 2 décembre",
      "description": ["🥬 paniers légumes", "🥔 pommes de terre", "🍞 pain"]
    }
  ]
}
```

Each event carries a `type` inferred from its summary by keyword matching:

| Type           | Summary matches                                    |
| -------------- | -------------------------------------------------- |
| `distribution` | contains "distribution" — real (`🍀 Distribution AMAPOLA`, plain `Distribution AMAPOLA`, `⚠️ Double distribution AMAPOLA`, …) **and** cancellations (`⚠️ Pas de distribution AMAPOLA`, …) |
| `apéro`        | contains "apéro" (`Amapéro visio`, `Apéro AMAPOLA`) or the whole word "pot" (`🍻 Pot AMAPOLA`, `🥂 Pot festif AMAPOLA`) |
| `visite`       | contains "visite" (`🍎🍐 Visite du verger…`)       |
| `atelier`      | contains "atelier" (`🥗 Atelier…`)                 |
| `other`        | anything else (Assemblée générale, Journée à la ferme, Potager, …) |

A cancellation is a `distribution` too: downstream, both the real event and
the "no distribution" notice are distribution-class, and the workflow
branches on the `canceled` flag to pick the email. Every event carries
`canceled`: `true` for a `⚠️ Pas de distribution` notice, `false`
otherwise.

"Potager" and "pote" do **not** match the whole word "pot". All-day
(`VALUE=DATE`) events are included with `all_day: true` and date-only
`start`/`end`.

Every event also carries `date_fr`: its local date rendered in French
("mercredi 9 décembre", with `1er` for the 1st), computed by the
function in Go — no date formatting in the data-orchestrator DSL.
Distribution-class events additionally carry `title` — the short subject
title ("🍀 Distribution" or "⚠️ Pas de distribution"). The subject is
`title` + the connector that fits the branch: `du` for a real
distribution (`🍀 Distribution du mercredi 9 décembre`), `ce` for a
cancellation (`⚠️ Pas de distribution ce mercredi 30 décembre`).

#### 200 — events of a range or keyword

A multi-day period replaces `date` with the inclusive `from`/`to` bounds:

```json
{"from":"2026-12-07","to":"2026-12-13","timezone":"Europe/Paris","events":[…]}
```

#### 200 — no events in that period

Any valid period returns 200; an empty list simply means nothing is scheduled:

```json
{"date":"2026-12-04","timezone":"Europe/Paris","events":[]}
```

#### 400 — invalid date

```json
{"error":"invalid date","detail":"expected YYYY-MM-DD"}
```

#### 400 — invalid period

An unrecognized value (neither a `YYYY-MM-DD` date, a `YYYY-MM-DD/YYYY-MM-DD`
range, nor a keyword):

```json
{
  "error": "invalid period",
  "detail": "expected a date, a date range, or a keyword"
}
```

#### 502 — calendar unavailable

```json
{"error":"calendar unavailable"}
```

Other endpoints:

- `GET /healthz` → `{"status":"ok"}`
- `OPTIONS /` → 204 with CORS headers (`Access-Control-Allow-Origin: *`)

`description` is always a JSON array. It is built from the `<li>` entries of
the event's HTML description: nested `<span>`/`<u>` tags are stripped, `<br>`
splits an entry, and whitespace is normalized. Plain-text descriptions are not
supported.

The feed is cached in memory for 5 minutes per function instance. If a refresh
fails, the last good copy is served.

## amapola-sendmail API

### `POST /`

Sends one email via regular Gmail SMTP (`smtp.gmail.com:587`, STARTTLS) and
returns 200 as soon as the mail server accepts the message. The body is plain
text (UTF-8). `to` accepts a single address or an array:

```json
{
  "from": "amapola@example.org",
  "to": ["member1@example.com", "member2@example.com"],
  "subject": "🍀 Inscriptions distribution du 12 décembre",
  "body": "Bonjour,\n\nLes inscriptions sont ouvertes."
}
```

#### 200 — accepted

```json
{"status":"ok"}
```

#### 400 — invalid request

```json
{"error":"invalid request","detail":"from is required"}
```

`from` and each `to` must be valid email addresses; `subject` and `body` are
required. Line breaks are rejected in `from`/`to`/`subject` to prevent SMTP
header injection, and unknown JSON fields are rejected.

#### 502 — mail server refused or unreachable

```json
{"error":"email not sent"}
```

`GET /healthz` returns `{"status":"ok"}`, and `OPTIONS /` returns 204 with CORS
headers.

### Env vars and secrets

| Variable      | Default           | Description                                        |
| ------------- | ----------------- | -------------------------------------------------- |
| `SMTP_HOST`   | `smtp.gmail.com`  | SMTP server host                                   |
| `SMTP_PORT`   | `587`             | SMTP server port (STARTTLS)                        |
| `SMTP_USER`   | from `amapola_email` | SMTP account used for authentication            |
| `SMTP_PASSWORD` | —                 | Gmail **app password**; a Scaleway *secret* env var |
| `SMTP_TIMEOUT`| `15s`             | overall SMTP operation timeout                     |

The function authenticates with `SMTP_PASSWORD` as a Gmail app password over
STARTTLS. Gmail only delivers mail whose `From` header is the authenticated
account (or a verified alias of it), so `from` must match `SMTP_USER`.

`SMTP_PASSWORD` is injected through `secret_environment_variables` in
`infra/main.tf`, so it is write-only on the API and never shown in the console.

### Private invocation

`amapola-sendmail` is deployed with `privacy = "private"`, so its HTTPS
endpoint rejects anonymous calls. No token is provisioned or needed here: the
Data Orchestrator's `serverless_function` call authenticates automatically, as
long as the workflow and the function are in the same project (they are — both
live in the `amapola` project).

To call it from a workflow, use the same DSL shape as
`infra/workflows/amapola-events.yaml`:

```yaml
do:
  - sendMail:
      call: serverless_function
      with:
        id: "__FUNCTION_ID__"
        region: "__FUNCTION_REGION__"
        method: POST
        body:
          from: amapola@example.org   # must match the amapola_email of the authenticated account
          to: member@example.com
          subject: Test
          body: Hello
```

The `__FUNCTION_ID__`/`__FUNCTION_REGION__` placeholders are patched at plan
time, exactly like the events workflow (with the function's bare UUID and
`var.region`).

A client **outside** data orchestration (local script, external service) would
need its own IAM credential with `FunctionsPrivateAccess`, sent as the
`X-Auth-Token` header — this repo does not provision one.

## Prerequisites

- Go 1.27.4 (local development)
- OpenTofu 1.9+
- Python 3 with PyYAML and jsonschema (for `make dsl-validate`)
- A configured Scaleway CLI profile named `amapola`, with permission to manage
  Functions in the existing `amapola` project

The project ID and the email addresses live in `infra/terraform.tfvars`
(gitignored — see `infra/terraform.tfvars.example`), and the provider
authenticates with the `amapola` profile from the shared Scaleway config file
(`~/.config/scw/config.yaml` by default):

```bash
scw config profile list   # ensure the "amapola" profile exists
```

`SCW_PROFILE` or the `scw_profile` variable can select another profile.
`SCW_CONFIG_PATH` can point at a different config file. If
`SCW_ACCESS_KEY`/`SCW_SECRET_KEY` are exported, they take precedence over the
profile, so unset them if you want the profile to be used.

## Local development

`go.work` at the repository root includes both function modules, so `gopls` and
the VS Code Go extension discover them when you open the repository root.

```bash
make test
make dev                     # amapola-events on :8080
FUNCTION=amapola-sendmail make dev   # amapola-sendmail on :8080
```

Then:

```bash
curl 'http://localhost:8080/?date=2026-12-02'
curl 'http://localhost:8080/?date=2026-12-02/2026-12-13'   # range → {"from","to"}
curl 'http://localhost:8080/?date=this-week'               # keyword: Monday→Sunday
curl 'http://localhost:8080/?date=2026-12-30'   # 200: cancelled day, typed "other"
curl 'http://localhost:8080/?date=2026-12-04'   # 200: {"events": []}
```

The events server fetches the public Google Calendar feed.
`CALENDAR_URL` has **no compiled-in default**, so export it for local runs
(e.g. the `calendar_url` value from `infra/terraform.tfvars`); without it the
server answers 502 `calendar unavailable`. Environment variables understood by
that function:

| Variable       | Default                              | Description                     |
| -------------- | ------------------------------------ | ------------------------------- |
| `CALENDAR_URL` | none (required)                    | public iCalendar feed URL, no compiled-in default |
| `TIMEZONE`     | `Europe/Paris`                       | timezone for date matching      |
| `CACHE_TTL`    | `5m`                                 | in-memory feed cache duration   |

The sendmail server only starts delivering to the real Gmail server when
`SMTP_USER` and `SMTP_PASSWORD` are set — without them it answers 500. Export
them to send real mail locally:

```bash
SMTP_USER=amapola@example.org SMTP_PASSWORD=your-app-password go run ./cmd/dev   # use the real amapola_email
```

The sendmail tests need no credentials: `go test ./...` speaks to an in-process
fake SMTP server and asserts the message the function would send.

## Deploy with OpenTofu

```bash
make validate
make plan
make apply
```

`make plan`, `make apply` and `make validate` run the Go tests first and then
`make dsl-validate`, which checks every `infra/workflows/*.yaml` against the
vendored Open Workflow Specification schema
(`infra/workflows/schema/workflow-1.0.3.json`, see `infra/workflows/schema/README.md`)
so structural DSL errors fail before `tofu` runs instead of at `apply` time.
The `archive_file` data source builds `infra/.build/amapola-events.zip` during
plan, and the function is deployed when `zip_hash` changes.

`project_id`, `amapola_email` and `calendar_url` have **no defaults** (and
`smtp_password` none either when set): they must be provided in
`infra/terraform.tfvars` — copy `infra/terraform.tfvars.example` and fill in the
values before `make apply`. The file is gitignored, so those values (including
the calendar feed URL) never land in the repository.

The email **recipient** is *not* a Terraform variable: the Data Orchestrator
workflow receives it as a run-time `email_recipient` input, so each manual run
passes it (see [Data Orchestrator workflow](#data-orchestrator-workflow)).

Show the URL:

```bash
tofu -chdir=infra output -raw events_url
```

Invoke it:

```bash
curl "$(tofu -chdir=infra output -raw events_url)/?date=2026-12-02"
```

Destroy everything:

```bash
make destroy
```

Privacy is per-function in `infra/main.tf`:

- `amapola-events` is **public** by default (controlled by the
  `privacy` variable). Set `privacy = "private"` in `infra/terraform.tfvars`
  to require Scaleway IAM authentication.
- `amapola-sendmail` is always **private**.

Before deploying `amapola-sendmail`, set the Gmail app password: either in
`infra/terraform.tfvars` (see `infra/terraform.tfvars.example`) or via the
`TF_VAR_smtp_password` environment variable (see below). Either way it is
stored on the function as a Scaleway *secret* environment variable. With
`SMTP_USER`/`SMTP_PASSWORD` unset the function deploys but answers 500.

### Exporting `smtp_password` from the shell

Any OpenTofu variable can be supplied as `TF_VAR_<name>` before running
`make apply`, without touching `terraform.tfvars`. `read -s` prompts for the
password so it never lands in shell history:

```bash
read -s TF_VAR_smtp_password
export TF_VAR_smtp_password
make apply
unset TF_VAR_smtp_password
```

**Precedence caveat:** `terraform.tfvars` wins over `TF_VAR_` variables, so
leave `smtp_password` commented out in `infra/terraform.tfvars` (as in
`terraform.tfvars.example`) when you want the shell variable to take effect.
The value is `sensitive` in OpenTofu and write-only on the Scaleway API, so it
is never displayed, and `unset` after `make apply` clears it from your shell.

Calls from the Data Orchestrator workflow are authenticated automatically; no
token setup is needed (see [Private invocation](#private-invocation)).

## Data Orchestrator workflow

`infra/workflows/amapola-events.yaml` defines a Data Orchestrator workflow
that calls both functions and returns the events content. It is managed by the
`scaleway_dataorchestrator_workflow.events` resource, so it is created by
`make apply`:

> **Validate the DSL locally.** `make dsl-validate` (part of `make validate`,
> `plan` and `apply`) checks the YAML against the Open Workflow Specification
> 1.0.3 schema vendored at `infra/workflows/schema/`. It catches structural
> failures like a task whose value is a list instead of a task object — the bug
> that produced `cannot unmarshal array into Go value of type
> map[string]interface {}` from the API — plus unknown `call` types and
> `serverless_function` calls missing `id`/`region`. See
> `infra/workflows/schema/README.md` for why the schema is vendored and how to
> upgrade it. Function IDs and regions (the `__…__` placeholders) stay valid
> strings here; the API still checks them at `apply` time.

```yaml
# The workflow input requires an email_recipient, passed as
# {"email_recipient": "..."} on each manual run — it is not baked in.
input:
  schema:
    format: json
    document:
      type: object
      properties:
        email_recipient:
          type: string
          format: email
      required: [email_recipient]

do:
  - getEvents:
      - fetchEvents:
          call: serverless_function
          with:
            id: "__FUNCTION_ID__"
            region: "__FUNCTION_REGION__"
            method: GET
            query:
              date: "this-week"

  - routeDistribution:
      switch:
        - hasDistribution:
            when: '.events | map(select(.type == "distribution")) | length > 0'
            then: routeCancellation
        - default:
            then: done   # no distribution at all → no email

  - routeCancellation:
      switch:
        # The FIRST distribution drives the email, via the `canceled` flag.
        - canceled:
            when: '.events | map(select(.type ==
              "distribution"))[0].canceled == true'
            then: sendCancellationEmail
        - default:
            then: sendDistributionEmail

  - sendDistributionEmail:
      call: serverless_function
      with:
        id: "__SENDMAIL_FUNCTION_ID__"
        region: "__SENDMAIL_FUNCTION_REGION__"
        method: POST
        body:
          from: "__SENDMAIL_FROM__"
          to: '${ .email_recipient }'
          # whole ${ } expression — DOR does not interpolate ${...} embedded
          # inside a larger string
          subject: '${ (.events | map(select(.type == "distribution"))[0]) as
            $e | $e.title + " du " + $e.date_fr }'
          body: '${ (.events | map(select(.type == "distribution")))[0] ... }'
      output:
        as: '${ $input + { email: . } }'
      then: done

  - sendCancellationEmail:
      call: serverless_function
      with:
        id: "__SENDMAIL_FUNCTION_ID__"
        region: "__SENDMAIL_FUNCTION_REGION__"
        method: POST
        body:
          from: "__SENDMAIL_FROM__"
          to: '${ .email_recipient }'
          # body must NOT carry the "Rendez-vous…" line of a real distribution
          subject: '${ (.events | map(select(.type == "distribution"))[0]) as
            $e | $e.title + " ce " + $e.date_fr }'
          body: "Aucune distribution prévue cette semaine."
      output:
        as: '${ $input + { email: . } }'
      then: done

  - done:
      set:
        status: done
```

> **Two emails, or none.** A `serverless_function` call's output
> *replaces* the workflow data, so each email task merges its result back with
> `output.as` (`${ $input + { email: . } }`) and the events content survives in
> the output. When the week has a distribution-class event, one of the two
> email tasks runs (real vs cancelled); when it has none, no email is sent.

- **Requests this week.** The `fetchEvents` task passes
  `?date=this-week`, so each run covers the current Monday→Sunday. The
  keyword is resolved by the function in `Europe/Paris` (DST-correct, in Go —
  computing the date in the DSL would use UTC and be wrong between midnight
  and 01:00/02:00 Paris time).
- **The workflow only cares about `type == "distribution"`.** The function
  returns every event of the period, each with a `type`. The `switch` filters
  them with jq `map(select(.type == "distribution"))`, so apéros, visites,
  ateliers and "other" events are ignored — but cancellations
  (`⚠️ Pas de distribution`, also typed `distribution`) are NOT: the email is
  picked on the first distribution's `canceled` flag.
- **No 404 to catch anymore.** The function returns 200 with `{"events": []}`
  on a period with no events, so the previous catch clause is gone.
- **An email goes out exactly when a distribution exists** — real or
  cancelled — and a second `switch` (`routeCancellation`) on the **first
  distribution's `canceled`** flag chooses its flavor. The email is sent to the
  run-time `email_recipient` input:
  - **Real distribution week** → `sendDistributionEmail`. The subject and
    body are composed at runtime from the event data via whole-value `${ }`
    expressions. The response of a range has no top-level `date`, so the
    subject renders the **first distribution** of the week's own start date —
    `🍀 Distribution du mercredi 9 décembre` (the AMAPOLA word is not part of
    the title) — and the body renders the
    same event's French date (`date_fr`, computed by the function in Go — no
    date math in the DSL), a time slot built from its start/end times
    (`entre 18h45 et 20h00`) and its **panier items** from its
    `description`:

    ```text
    Rendez-vous mercredi 9 décembre entre 18h45 et 20h00 à la Maison de l'Environnement.

    Contenu du panier :
    • 🥬 paniers légumes
    • 🥔 pommes de terre
    • 🍞 pain
    ```

  - **Cancelled ("Pas de distribution") week** → `sendCancellationEmail`.
    Subject `⚠️ Pas de distribution ce mercredi 30 décembre`; the body is a
    short static line — **no "Rendez-vous…" line**, no panier section:
    `Aucune distribution prévue cette semaine.`

  - **No distribution at all** → no email: `routeDistribution`'s `default`
    goes straight to `done`.
- **Events content recorded.** `getEvents` merges its response into the
  run-time input (`output.as: '${ $input + . }'`), so the input's `email_recipient`
  stays alongside the GET response (`from`/`to`, `timezone`, `events`). Both
  email tasks then use `output.as` to keep that in the final output next to
  `email: {"status":"ok"}` and `status: "done"`; on a no-distribution week no
  email task runs and the output is `{email_recipient: ..., events: [...],
  status: "done"}`.
- **`then` must name a task.** Never use a flow-directive keyword like `end`;
  the DOR runtime reports `flow directive target not found`. Add a terminal
  task instead.
- **Expressions are whole-value.** DOR's strict expression mode evaluates a
  value only when the *entire* string is a `${ ... }` expression. An
  embedded expression inside a larger string is passed through literally
  (observed in a test email), so interpolated strings must be composed whole
  in jq (see the `subject` expression in `infra/workflows/amapola-events.yaml`,
  which is built entirely in one `${ }`).
- **502 is not caught.** A calendar fetch failure still fails the workflow, and
  so does an email delivery failure.

The `id`, `region` and `__SENDMAIL_FROM__` placeholders are replaced at plan
time with each function's bare UUID (the Terraform `id` attribute is
`{region}/{uuid}`), `var.region` and `var.amapola_email`. The email recipient is
**not** baked in: the workflow declares an `input` schema requiring an
`email_recipient` string, so every run must provide it. Run it manually from the
console (the "Run" dialog asks for the input) or via the API, passing
`{"email_recipient": "recipient@example.org"}` — with that schema, a run without
a recipient fails upfront instead of emailing a stale address. `getEvents`
merges its response back into the input (`output.as: '${ $input + . }'`) so the
recipient survives the call; both email tasks send to `${ .email_recipient }`.

The workflow definition itself is created in `fr-par`, the only region Data
Orchestrator supports at the moment, while the functions may live in another
region. Note that a `cron_schedule` can only set a schedule and timezone — it
cannot provide a run-time input — so scheduled runs would have no recipient to
send to (the actual AMAPOLA run is triggered manually with the input).

Show the IDs:

```bash
tofu -chdir=infra output -raw events_function_id
tofu -chdir=infra output -raw events_workflow_id
```

The workflow has no schedule. Trigger it manually from the console or add a
`cron_schedule` block to the resource, for example a daily run at 08:00 Paris
time:

```hcl
cron_schedule = {
  schedule            = "0 8 * * *"
  timezone_identifier = var.timezone
}
```

## Adding another function

1. Create `functions/<name>/` with its own `go.mod` and an exported handler at
   the module root:

   ```go
   package handler

   import "net/http"

   func Handle(w http.ResponseWriter, r *http.Request) {
       // ...
   }
   ```

2. Add an entry to `local.functions` in `infra/main.tf`:

   ```hcl
   my-function = {
     source_dir  = "${path.module}/../functions/my-function"
     handler     = "Handle"
     runtime     = "go126"
     privacy     = "public"            # or "private"
     environment = tomap({})
     # Anything sensitive goes here: write-only, never shown in the console.
     secret_environment = tomap({})
   }
   ```

3. Run `make plan && make apply`. The new function is created alongside the
   existing ones, and its URL appears in `tofu -chdir=infra output function_urls`.

## Notes

- The calendar feed is public, so the function needs no Scaleway resource
  permissions; it only needs outbound HTTPS access.
- Dates are matched by the event start date in `Europe/Paris`. The feed has no
  recurring events, so no RRULE expansion is needed.
- The parser accepts UTC `DTSTART`/`DTEND` values and all-day (`VALUE=DATE`)
  events. `TZID` events are still skipped without failing the feed (their
  DTSTART cannot be parsed).
- The in-memory cache is per instance and is lost on cold start. That is fine
  for a feed that changes a few times per week.
- OpenTofu state is local (`infra/terraform.tfstate`). For CI, add an S3
  backend pointing at Scaleway Object Storage.
- The zip is built by the `archive_file` **data source** during plan. If you
  split `plan` and `apply` across separate CI jobs, switch it to the
  `archive_file` **resource** so the archive is persisted between the jobs.
- `amapola-sendmail` uses Gmail's regular SMTP (`smtp.gmail.com:587`, STARTTLS)
  with an app password, not the Gmail API. The password never crosses the
  network outside TLS, and is injected as a Scaleway secret environment
  variable. Gmail requires `from` to be `SMTP_USER` (or a verified alias).
- Calls from the Data Orchestrator to the private `amapola-sendmail` are
  authenticated automatically by the platform (same project); this repo
  provisions no IAM credential for it.
- The sendmail tests run a fake SMTP server in-process, so they need no real
  credentials or network access.
