# Stops before anything changes when the Google Cloud project or the Cloudflare
# zone is not the expected one. The AWS account is guarded by the provider.
data "google_project" "this" {
  project_id = var.gcp_project_id
  lifecycle {
    postcondition {
      condition     = self.number == var.gcp_project_number
      error_message = "The Google Cloud project has another number than gcp_project_number."
    }
  }
}

data "cloudflare_zone" "this" {
  zone_id = var.cloudflare_zone_id
  lifecycle {
    postcondition {
      condition     = self.name == var.zone_name && self.account.id == var.cloudflare_account_id
      error_message = "The Cloudflare zone is not zone_name of cloudflare_account_id."
    }
  }
}
