# The identities of the functions, and the trust of Google Cloud in the
# worker's. What a role may do with data is added by the app stack.
locals {
  assume_lambda = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
      Action    = "sts:AssumeRole"
      Condition = { StringEquals = { "aws:SourceAccount" = var.aws_account_id } }
    }]
  })
  pool_id     = "guardrake-${var.env}"
  provider_id = "aws-outbound"
  # The full name of the provider below, as a token names it.
  provider_name = "iam.googleapis.com/projects/${data.google_project.this.number}/locations/global/workloadIdentityPools/${local.pool_id}/providers/${local.provider_id}"
  audience      = "https://${local.provider_name}"
}

# A setting of the whole account, with its own issuer URL.
resource "aws_iam_outbound_web_identity_federation" "this" {}

resource "aws_iam_role" "ingest" {
  name               = "guardrake-${var.env}-ingest"
  assume_role_policy = local.assume_lambda
}

resource "aws_iam_role" "worker" {
  name               = "guardrake-${var.env}-worker"
  assume_role_policy = local.assume_lambda
}

resource "aws_iam_role_policy" "worker_identity" {
  name = "web-identity-token"
  role = aws_iam_role.worker.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "sts:GetWebIdentityToken"
      Resource = "*"
      Condition = {
        "ForAllValues:StringEquals" = { "sts:IdentityTokenAudience" = local.audience }
        Null                        = { "sts:IdentityTokenAudience" = "false" }
        StringEquals                = { "sts:SigningAlgorithm" = "RS256" }
        NumericLessThanEquals       = { "sts:DurationSeconds" = 3600 }
      }
    }]
  })
}

resource "google_project_service" "this" {
  for_each           = toset(["aiplatform.googleapis.com", "iam.googleapis.com", "sts.googleapis.com"])
  service            = each.key
  disable_on_destroy = false
}

resource "google_iam_workload_identity_pool" "this" {
  workload_identity_pool_id = local.pool_id
  depends_on                = [google_project_service.this]
}

resource "google_iam_workload_identity_pool_provider" "aws" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.this.workload_identity_pool_id
  workload_identity_pool_provider_id = local.provider_id
  attribute_mapping                  = { "google.subject" = "assertion.sub" }
  attribute_condition                = "assertion.sub == '${aws_iam_role.worker.arn}'"
  oidc {
    issuer_uri        = aws_iam_outbound_web_identity_federation.this.issuer_identifier
    allowed_audiences = [local.audience]
  }
}

resource "google_project_iam_member" "worker_vertex" {
  project = var.gcp_project_id
  role    = "roles/aiplatform.user"
  member  = "principal://iam.googleapis.com/${google_iam_workload_identity_pool.this.name}/subject/${aws_iam_role.worker.arn}"
}

# The function of the web API, which holds no credential of a repository, and the
# function that holds it. Neither runs what a model writes.
resource "aws_iam_role" "api" {
  name               = "guardrake-${var.env}-api"
  assume_role_policy = local.assume_lambda
}

resource "aws_iam_role" "repo" {
  name               = "guardrake-${var.env}-repo"
  assume_role_policy = local.assume_lambda
}

# The function that logs in to Claude. It only writes the token.
resource "aws_iam_role" "login" {
  name               = "guardrake-${var.env}-login"
  assume_role_policy = local.assume_lambda
}
