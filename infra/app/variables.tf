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

variable "cloudflare_account_id" {
  type        = string
  description = "Must be the account foundation was applied to."
}

variable "image_tag" {
  type        = string
  description = "Tag of the image in ECR, pushed by make image."
}

variable "allowed_repos" {
  type        = list(string)
  description = "Repositories (owner/name) a task may work on."
  validation {
    condition     = length(var.allowed_repos) > 0 && alltrue([for r in var.allowed_repos : can(regex("^[^/,]+/[^/,]+$", r))])
    error_message = "allowed_repos needs at least one owner/name."
  }
}

variable "worker_concurrency" {
  type        = number
  description = "Tasks that run at once. The SQS event source always holds to it."
  default     = 3
  validation {
    condition     = var.worker_concurrency >= 2
    error_message = "An SQS event source takes a concurrency of 2 or more."
  }
}

variable "reserve_worker_concurrency" {
  type        = bool
  description = "Also reserve worker_concurrency for the worker. Lambda keeps 10 unreserved, so it needs an account quota of 10 plus worker_concurrency or more (a new account has 10)."
  default     = false
}

variable "model_id" {
  type    = string
  default = "gemini-4-neon"
}

variable "model_location" {
  type    = string
  default = "global"
}

variable "guest_image" {
  type    = string
  default = "golang:1.27-alpine"
}

variable "github_app_id" {
  type        = string
  description = "ID of the GitHub App. Empty until it is registered; tasks then fail with a message that says so."
  default     = ""
}

variable "claude_model" {
  type        = string
  description = "Model of Claude Code. Empty is the default of the account."
  default     = ""
}

variable "task_token_limit" {
  type        = number
  description = "Per-task LLM token budget (0 disables the limit)."
  default     = 2000000
}

variable "daily_token_limit" {
  type        = number
  description = "Daily LLM token budget across all tasks (0 disables the limit)."
  default     = 10000000
}

variable "token_pricing_json" {
  type        = string
  description = "JSON map of model ID to per-1M token USD pricing (input, output, cache_write, cache_read)."
  default     = ""
}
