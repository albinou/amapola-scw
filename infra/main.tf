provider "scaleway" {
  profile    = var.scw_profile
  region     = var.region
  project_id = var.project_id
}

locals {
  # Add new functions here. Each key becomes the Scaleway function name, and
  # source_dir must point at a Go module whose root contains the handler.
  functions = {
    amapola-distribution = {
      source_dir = "${path.module}/../functions/amapola-distribution"
      handler    = "Handle"
      runtime    = "go126"
      environment = tomap({
        CALENDAR_URL = var.calendar_url
        TIMEZONE     = var.timezone
        CACHE_TTL    = "5m"
      })
    }
  }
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
  privacy      = var.privacy
  memory_limit = var.memory_limit
  timeout      = var.timeout
  min_scale    = 0
  max_scale    = var.max_scale

  zip_file = data.archive_file.functions[each.key].output_path
  zip_hash = data.archive_file.functions[each.key].output_base64sha256
  deploy   = true

  environment_variables = each.value.environment
}
