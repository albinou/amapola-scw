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
