# The state of the service. The stack reads foundation only to make sure that it
# was applied to the same account.
data "terraform_remote_state" "foundation" {
  backend = "s3"
  config = {
    bucket              = var.state_bucket
    key                 = "${var.env}/foundation.tfstate"
    region              = var.aws_region
    allowed_account_ids = [var.aws_account_id]
  }
}

locals {
  name = "guardrake-${var.env}"
}

resource "aws_dynamodb_table" "tasks" {
  name                        = "${local.name}-tasks"
  billing_mode                = "PAY_PER_REQUEST"
  hash_key                    = "pk"
  deletion_protection_enabled = true
  attribute {
    name = "pk"
    type = "S"
  }
  ttl {
    attribute_name = "expires_at"
    enabled        = true
  }
  lifecycle {
    prevent_destroy = true
    precondition {
      condition     = startswith(data.terraform_remote_state.foundation.outputs.worker_role.arn, "arn:aws:iam::${var.aws_account_id}:")
      error_message = "foundation was applied to another account."
    }
  }
}

resource "aws_s3_bucket" "artifacts" {
  bucket = "${local.name}-artifacts-${var.aws_account_id}"
  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_s3_bucket_public_access_block" "artifacts" {
  bucket                  = aws_s3_bucket.artifacts.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_lifecycle_configuration" "artifacts" {
  bucket = aws_s3_bucket.artifacts.id
  # The longest time an approval can be waited for is 72 hours.
  rule {
    id     = "artifacts"
    status = "Enabled"
    filter {
      prefix = "artifacts/"
    }
    expiration {
      days = 3
    }
  }
  rule {
    id     = "workspaces"
    status = "Enabled"
    filter {
      prefix = "workspaces/"
    }
    expiration {
      days = 1
    }
  }
}

resource "aws_s3_bucket_policy" "artifacts" {
  bucket = aws_s3_bucket.artifacts.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Sid       = "TLSOnly"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [aws_s3_bucket.artifacts.arn, "${aws_s3_bucket.artifacts.arn}/*"]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    }]
  })
  depends_on = [aws_s3_bucket_public_access_block.artifacts]
}

resource "aws_sqs_queue" "dead" {
  name                      = "${local.name}-tasks-dead"
  message_retention_seconds = 1209600
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue" "tasks" {
  name = "${local.name}-tasks"
  # Longer than the function that reads it may run (30 minutes).
  visibility_timeout_seconds = 3 * 3600
  sqs_managed_sse_enabled    = true
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.dead.arn
    maxReceiveCount     = 3
  })
}

# What the function of the repository is asked to do: prepare a workspace, or
# open a pull request.
resource "aws_sqs_queue" "repo_dead" {
  name                      = "${local.name}-repo-dead"
  message_retention_seconds = 1209600
  sqs_managed_sse_enabled   = true
}

resource "aws_sqs_queue" "repo" {
  name = "${local.name}-repo"
  # Longer than the function that reads it may run (10 minutes).
  visibility_timeout_seconds = 3600
  sqs_managed_sse_enabled    = true
  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.repo_dead.arn
    maxReceiveCount     = 3
  })
}
