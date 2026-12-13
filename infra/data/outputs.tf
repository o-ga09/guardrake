output "table" {
  value = { name = aws_dynamodb_table.tasks.name, arn = aws_dynamodb_table.tasks.arn }
}

output "bucket" {
  value = { name = aws_s3_bucket.artifacts.bucket, arn = aws_s3_bucket.artifacts.arn }
}

output "queue" {
  value = { url = aws_sqs_queue.tasks.url, arn = aws_sqs_queue.tasks.arn }
}
