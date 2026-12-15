provider "scaleway" {
  profile    = var.scw_profile
  region     = var.region
  project_id = var.project_id
}

locals {
  # Add new functions here. Each key becomes the Scaleway function name, and
  # source_dir must point at a Go module whose root contains the handler.
  # `privacy` and the env maps are per-function: amapola-events stays public,
  # while amapola-sendmail is private because it can send mail.
  functions = {
    amapola-events = {
      source_dir = "${path.module}/../functions/amapola-events"
      handler    = "Handle"
      runtime    = "go126"
      privacy    = var.privacy
      environment = tomap({
        CALENDAR_URL = var.calendar_url
        TIMEZONE     = var.timezone
        CACHE_TTL    = "5m"
      })
      secret_environment = tomap({})
    }
    amapola-sendmail = {
      source_dir = "${path.module}/../functions/amapola-sendmail"
      handler    = "Handle"
      runtime    = "go126"
      privacy    = "private" # SMTP credentials would be exposed by a public function.
      environment = tomap({
        SMTP_HOST = var.smtp_host
        SMTP_PORT = var.smtp_port
        SMTP_USER = var.amapola_email
      })
      # The Gmail app password is a Scaleway secret environment variable:
      # write-only on the API and never displayed in the console.
      secret_environment = var.smtp_password == "" ? tomap({}) : tomap({
        SMTP_PASSWORD = var.smtp_password
      })
    }
  }

  # scaleway_function.id is "{region}/{uuid}", but Data Orchestrator expects
  # the bare function UUID.
  events_function_id = element(
    split("/", scaleway_function.functions["amapola-events"].id),
    1,
  )
  sendmail_function_id = element(
    split("/", scaleway_function.functions["amapola-sendmail"].id),
    1,
  )
}

resource "scaleway_function_namespace" "this" {
  name        = var.namespace_name
  description = "AMAPOLA serverless functions"
  region      = var.region
}

data "archive_file" "functions" {
  for_each = local.functions

  type             = "zip"
  source_dir       = each.value.source_dir
  output_path      = "${path.module}/.build/${each.key}.zip"
  output_file_mode = "0666"
  excludes         = ["cmd/**", "testdata/**", "**/*_test.go"]
}

resource "scaleway_function" "functions" {
  for_each = local.functions

  namespace_id = scaleway_function_namespace.this.id
  name         = each.key
  description  = "AMAPOLA function: ${each.key}"
  runtime      = each.value.runtime
  handler      = each.value.handler
  privacy      = each.value.privacy
  memory_limit = var.memory_limit
  timeout      = var.timeout
  min_scale    = 0
  max_scale    = var.max_scale

  zip_file = data.archive_file.functions[each.key].output_path
  zip_hash = data.archive_file.functions[each.key].output_base64sha256
  deploy   = true

  environment_variables        = each.value.environment
  secret_environment_variables = each.value.secret_environment
}

resource "scaleway_dataorchestrator_workflow" "events" {
  name        = "amapola-events"
  description = "Fetch today's events from the amapola-events function and email the run-time email_recipient input about distributions."

  # Data Orchestrator only supports fr-par for now, while var.region may target
  # another region for the functions.
  region = "fr-par"

  # Recipient of the distribution emails, exposed to the workflow definition as
  # the environment variable `email_recipient`. The DSL is deliberately left
  # alone: it still takes the recipient from the run-time input, so this env
  # var is informational for the workflow definition.
  environment_variables = {
    email_recipient = var.email_recipient
  }

  # Weekly distribution reminder: every Tuesday at 17:00 Europe/Paris time.
  # DOR cron schedules accept a schedule + timezone + overlap policy only —
  # they cannot carry a run-time input payload, so a scheduled run starts with
  # no input. overlap must be set explicitly: the API defaults it to "forbid"
  # on read, and the provider would otherwise plan null → "forbid" and fail
  # with "unexpected new value" after apply.
  cron_schedule = {
    schedule            = "0 17 * * 2"
    timezone_identifier = var.timezone
    overlap             = "forbid"
  }

  # The DSL is kept as YAML for readability. Data Orchestrator references a
  # function by ID and region, so the placeholders are replaced at plan time.
  # The email recipient is NOT among them: it is supplied as a run-time input
  # (`email_recipient`) to each workflow run.
  workflow_dsl = replace(
    replace(
      replace(
        replace(
          replace(
            file("${path.module}/workflows/amapola-events.yaml"),
            "__FUNCTION_ID__",
            local.events_function_id,
          ),
          "__FUNCTION_REGION__",
          var.region,
        ),
        "__SENDMAIL_FUNCTION_ID__",
        local.sendmail_function_id,
      ),
      "__SENDMAIL_FUNCTION_REGION__",
      var.region,
    ),
    "__SENDMAIL_FROM__",
    var.amapola_email,
  )
}
