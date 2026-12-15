variable "project_id" {
  description = "Scaleway project ID for the existing amapola project. No default: it is identifying, so it lives in terraform.tfvars (gitignored)."
  type        = string
}

variable "scw_profile" {
  description = "Scaleway CLI profile used for authentication."
  type        = string
  default     = "amapola"
}

variable "region" {
  description = "Scaleway region for the functions namespace."
  type        = string
  default     = "fr-par"
}

variable "namespace_name" {
  description = "Name of the Serverless Functions namespace."
  type        = string
  default     = "amapola"
}

variable "calendar_url" {
  description = "Public iCalendar feed URL, injected as CALENDAR_URL. No default, and deliberately no calendar URL in this repository: set it in terraform.tfvars (gitignored)."
  type        = string
}

variable "timezone" {
  description = "Timezone used to interpret requested dates."
  type        = string
  default     = "Europe/Paris"
}

variable "privacy" {
  description = "Privacy of the amapola-events function (public or private). amapola-sendmail is always private."
  type        = string
  default     = "public"

  validation {
    condition     = contains(["public", "private"], var.privacy)
    error_message = "privacy must be either public or private."
  }
}

variable "smtp_host" {
  description = "SMTP server host used by amapola-sendmail (regular Gmail SMTP)."
  type        = string
  default     = "smtp.gmail.com"
}

variable "smtp_port" {
  description = "SMTP server port used by amapola-sendmail (STARTTLS)."
  type        = string
  default     = "587"

  validation {
    condition     = try(tonumber(var.smtp_port), 0) >= 1 && try(tonumber(var.smtp_port), 0) <= 65535
    error_message = "smtp_port must be a TCP port between 1 and 65535."
  }
}

variable "amapola_email" {
  description = "Gmail account that authenticates to SMTP and owns the public calendar feed. Gmail only accepts mail whose From matches this account (or a verified alias). No default: set in terraform.tfvars (gitignored)."
  type        = string
}

variable "email_recipient" {
  description = "Recipient of the distribution emails, set as the email_recipient environment variable on the Data Orchestrator workflow definition. Not used by the DSL (which reads the run-time email_recipient input). No default: set in terraform.tfvars (gitignored)."
  type        = string
}

variable "smtp_password" {
  description = "Gmail app password for amapola_email. Stored as a Scaleway secret environment variable on amapola-sendmail."
  type        = string
  sensitive   = true
  default     = ""
}

variable "memory_limit" {
  description = "Memory allocated to each function, in MB."
  type        = number
  default     = 128

  validation {
    condition     = contains([128, 256, 512, 1024, 2048, 3072, 4096], var.memory_limit)
    error_message = "memory_limit must be one of 128, 256, 512, 1024, 2048, 3072, 4096."
  }
}

variable "timeout" {
  description = "Function timeout in seconds."
  type        = number
  default     = 30

  validation {
    condition     = var.timeout >= 1 && var.timeout <= 300
    error_message = "timeout must be between 1 and 300 seconds."
  }
}

variable "max_scale" {
  description = "Maximum number of function instances."
  type        = number
  default     = 5

  validation {
    condition     = var.max_scale >= 0
    error_message = "max_scale must be zero or greater."
  }
}
