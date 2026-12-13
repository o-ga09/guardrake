terraform {
  required_version = ">= 1.14"
  required_providers {
    aws        = { source = "hashicorp/aws", version = "~> 6.0" }
    google     = { source = "hashicorp/google", version = "~> 7.0" }
    cloudflare = { source = "cloudflare/cloudflare", version = "~> 5.0" }
  }
}

provider "aws" {
  region              = var.aws_region
  allowed_account_ids = [var.aws_account_id]
  default_tags {
    tags = { project = "guardrake", env = var.env, stack = "foundation" }
  }
}

provider "aws" {
  alias               = "us_east_1"
  region              = "us-east-1"
  allowed_account_ids = [var.aws_account_id]
  default_tags {
    tags = { project = "guardrake", env = var.env, stack = "foundation" }
  }
}

provider "google" {
  project = var.gcp_project_id
}

# The token is read from CLOUDFLARE_API_TOKEN.
provider "cloudflare" {}
