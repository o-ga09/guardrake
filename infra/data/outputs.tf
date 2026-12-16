output "table" {
  value = { name = aws_dynamodb_table.tasks.name, arn = aws_dynamodb_table.tasks.arn }
}

output "bucket" {
  value = { name = aws_s3_bucket.artifacts.bucket, arn = aws_s3_bucket.artifacts.arn }
}

output "queue" {
  value = { url = aws_sqs_queue.tasks.url, arn = aws_sqs_queue.tasks.arn }
}

output "repo_queue" {
  value = { url = aws_sqs_queue.repo.url, arn = aws_sqs_queue.repo.arn }
}

output "user_pool" {
  value = {
    client_id = aws_cognito_user_pool_client.web.id
    issuer    = "https://cognito-idp.${var.aws_region}.amazonaws.com/${aws_cognito_user_pool.this.id}"
    domain    = "https://${aws_cognito_user_pool_domain.this.domain}.auth.${var.aws_region}.amazoncognito.com"
    # The identity provider the sign-in page goes to directly. Empty: the page of Cognito.
    identity_provider = local.google ? "Google" : ""
  }
}
