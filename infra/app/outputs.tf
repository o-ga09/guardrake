output "url" {
  value = "https://${local.foundation.domain_name}"
}

output "web_url" {
  value = "https://${local.foundation.web_domain_name}"
}

output "web_bucket" {
  value = aws_s3_bucket.web.bucket
}

output "web_distribution_id" {
  value = aws_cloudfront_distribution.web.id
}
