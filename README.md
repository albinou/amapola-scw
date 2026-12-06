# AMAPOLA Scaleway functions

Serverless functions for the AMAPOLA calendar, deployed on Scaleway with
OpenTofu.

The first function, `amapola-distribution`, takes a date and returns the
content of the matching **🍀 Distribution AMAPOLA** event from the public
Google Calendar feed:

```text
https://example.com/feed.ics
```

## Go version

The code is developed and tested locally with **Go 1.27.4**. Scaleway
Functions' newest Go runtime is `go126` (Go 1.26), so the module declares
`go 1.26` in `go.mod`. Using `go 1.27.4` in `go.mod` makes the Scaleway build
fail with a Go version mismatch. If you need Go 1.27.4 at runtime, deploy the
same code as a Serverless Container instead.

## Layout

```text
functions/
└── amapola-distribution/
    ├── go.mod
    ├── handler.go          # HTTP handler, routing, cache
    ├── ics.go              # iCalendar parser
    ├── text.go             # HTML <li> description → []string
    ├── cmd/dev/main.go     # local server (not deployed)
    └── testdata/sample.ics # test fixture
infra/
├── versions.tf
├── main.tf                 # namespace, zip archive, function
├── variables.tf
└── outputs.tf
```

Each function is its own Go module under `functions/`. The zip uploaded to
Scaleway contains the module root, with `cmd/`, `testdata/` and `*_test.go`
excluded.

## API

### `GET /?date=YYYY-MM-DD`

The date is interpreted in `Europe/Paris`. If `date` is omitted, the current
date in Paris is used. `GET /YYYY-MM-DD` is also accepted.

#### 200 — regular distribution

```json
{
  "date": "2026-12-02",
  "timezone": "Europe/Paris",
  "events": [
    {
      "uid": "30cku4896aoa3gsdeoa1ak7g0s@google.com",
      "summary": "🍀 Distribution AMAPOLA",
      "start": "2026-12-02T18:45:00+01:00",
      "end": "2026-12-02T20:00:00+01:00",
      "all_day": false,
      "description": ["🥬 paniers légumes", "🥔 pommes de terre", "🍞 pain"]
    }
  ]
}
```

Only events whose summary is exactly `🍀 Distribution AMAPOLA` are returned.
Plain `Distribution AMAPOLA` events and the `⚠️` variants (cancellation or
double distribution) are ignored, so those dates return a 404.

`all_day` is kept for API compatibility and is always `false`: only timed, UTC
events with the 🍀 title are supported.

#### 404 — no supported distribution that day

```json
{"date":"2026-12-04","timezone":"Europe/Paris","events":[]}
```

#### 400 — invalid date

```json
{"error":"invalid date","detail":"expected YYYY-MM-DD"}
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

## Prerequisites

- Go 1.27.4 (local development)
- OpenTofu 1.9+
- A configured Scaleway CLI profile named `amapola`, with permission to manage
  Functions in the existing `amapola` project

The project ID is hardcoded in `infra/variables.tf`, and the provider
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

`go.work` at the repository root includes the function module, so `gopls` and
the VS Code Go extension discover it when you open the repository root.

```bash
make test
make dev
```

Then:

```bash
curl 'http://localhost:8080/?date=2026-12-02'
curl 'http://localhost:8080/?date=2026-12-30'   # 404 (cancellation ignored)
curl 'http://localhost:8080/?date=2026-12-04'   # 404
```

The local server fetches the real Google Calendar feed. Environment variables
understood by the function:

| Variable       | Default                              | Description                     |
| -------------- | ------------------------------------ | ------------------------------- |
| `CALENDAR_URL` | the AMAPOLA public feed              | iCalendar feed URL              |
| `TIMEZONE`     | `Europe/Paris`                       | timezone for date matching      |
| `CACHE_TTL`    | `5m`                                 | in-memory feed cache duration   |

## Deploy with OpenTofu

```bash
make validate
make plan
make apply
```

`make plan` and `make apply` run the Go tests first. The `archive_file` data
source builds `infra/.build/amapola-distribution.zip` during plan, and the
function is deployed when `zip_hash` changes.

Show the URL:

```bash
tofu -chdir=infra output -raw distribution_url
```

Invoke it:

```bash
curl "$(tofu -chdir=infra output -raw distribution_url)/?date=2026-12-02"
```

Destroy everything:

```bash
make destroy
```

The function is **public** by default (`privacy = "public"`), so no token is
needed. Set `privacy = "private"` in `infra/terraform.tfvars` (or change the
default in `infra/variables.tf`) if you want to require Scaleway IAM
authentication.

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
     environment = tomap({})
   }
   ```

3. Run `make plan && make apply`. The new function is created alongside the
   existing one, and its URL appears in `tofu -chdir=infra output function_urls`.

## Notes

- The calendar feed is public, so the function needs no Scaleway resource
  permissions; it only needs outbound HTTPS access.
- Dates are matched by the event start date in `Europe/Paris`. The feed has no
  recurring events, so no RRULE expansion is needed.
- The parser only accepts UTC `DTSTART`/`DTEND` values. All-day and `TZID`
  events (none of which use the 🍀 title) are skipped without failing the feed.
- The in-memory cache is per instance and is lost on cold start. That is fine
  for a feed that changes a few times per week.
- OpenTofu state is local (`infra/terraform.tfstate`). For CI, add an S3
  backend pointing at Scaleway Object Storage.
- The zip is built by the `archive_file` **data source** during plan. If you
  split `plan` and `apply` across separate CI jobs, switch it to the
  `archive_file` **resource** so the archive is persisted between the jobs.
