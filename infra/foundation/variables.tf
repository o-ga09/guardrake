variable "env" {
  type        = string
  description = "Name of the environment, part of every resource name."
  validation {
    condition     = can(regex("^[a-z][a-z0-9]{1,9}$", var.env))
    error_message = "env must be 2 to 10 lower case letters or digits."
  }
}

variable "aws_account_id" {
  type        = string
  description = "The account this environment lives in. Any other is refused."
  validation {
    condition     = can(regex("^[0-9]{12}$", var.aws_account_id))
    error_message = "aws_account_id must be 12 digits."
  }
}

variable "aws_region" {
  type = string
}

variable "gcp_project_id" {
  type = string
}

variable "gcp_project_number" {
  type        = string
  description = "Number of gcp_project_id. A project with another number is refused."
}

variable "cloudflare_account_id" {
  type        = string
  description = "Account of the zone. A zone of another account is refused."
}

variable "cloudflare_zone_id" {
  type = string
}

variable "zone_name" {
  type    = string
  default = "o-ga09.com"
}

variable "domain_name" {
  type    = string
  default = "guardrake.o-ga09.com"
  validation {
    condition     = endswith(var.domain_name, ".o-ga09.com")
    error_message = "domain_name must be a subdomain of o-ga09.com."
  }
}

variable "web_domain_name" {
  type        = string
  description = "Domain of the web UI."
  default     = "app.guardrake.o-ga09.com"
  validation {
    condition     = endswith(var.web_domain_name, ".o-ga09.com")
    error_message = "web_domain_name must be a subdomain of o-ga09.com."
  }
}
