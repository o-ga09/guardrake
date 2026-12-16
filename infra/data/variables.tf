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

variable "state_bucket" {
  type        = string
  description = "Bucket of the states of the stacks below this one."
}

variable "google_client_id" {
  type        = string
  description = "Client ID of the OAuth client of Google. Empty keeps Google out of the sign-in. Its secret is read from SSM (see google_secret_parameter)."
  default     = ""
}
