output "function_urls" {
  description = "Public HTTPS URL of each deployed function."
  value = {
    for name, fn in scaleway_function.functions : name => "https://${fn.domain_name}"
  }
}

output "distribution_url" {
  description = "URL of the AMAPOLA distribution function."
  value       = "https://${scaleway_function.functions["amapola-distribution"].domain_name}"
}

output "sendmail_url" {
  description = "URL of the private AMAPOLA email function."
  value       = "https://${scaleway_function.functions["amapola-sendmail"].domain_name}"
}

output "distribution_function_id" {
  description = "Scaleway function ID, as referenced by Data Orchestrator."
  value       = local.distribution_function_id
}

output "distribution_workflow_id" {
  description = "ID of the AMAPOLA distribution Data Orchestrator workflow."
  value       = scaleway_dataorchestrator_workflow.distribution.id
}
