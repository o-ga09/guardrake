# The certificate of the domain, validated by a record in the Cloudflare zone.
# The record that points the domain at the API is in the app stack.
resource "aws_acm_certificate" "this" {
  domain_name       = var.domain_name
  validation_method = "DNS"
  lifecycle {
    create_before_destroy = true
  }
}

resource "cloudflare_dns_record" "certificate_validation" {
  # One domain name has one validation record; its values are known after the
  # certificate is requested.
  zone_id = data.cloudflare_zone.this.zone_id
  name    = trimsuffix(one(aws_acm_certificate.this.domain_validation_options).resource_record_name, ".")
  type    = one(aws_acm_certificate.this.domain_validation_options).resource_record_type
  content = trimsuffix(one(aws_acm_certificate.this.domain_validation_options).resource_record_value, ".")
  ttl     = 300
  proxied = false
}

resource "aws_acm_certificate_validation" "this" {
  certificate_arn         = aws_acm_certificate.this.arn
  validation_record_fqdns = [cloudflare_dns_record.certificate_validation.name]
}

# The certificate of the web UI. CloudFront takes one of us-east-1 only.
resource "aws_acm_certificate" "web" {
  provider          = aws.us_east_1
  domain_name       = var.web_domain_name
  validation_method = "DNS"
  lifecycle {
    create_before_destroy = true
  }
}

resource "cloudflare_dns_record" "web_certificate_validation" {
  zone_id = data.cloudflare_zone.this.zone_id
  name    = trimsuffix(one(aws_acm_certificate.web.domain_validation_options).resource_record_name, ".")
  type    = one(aws_acm_certificate.web.domain_validation_options).resource_record_type
  content = trimsuffix(one(aws_acm_certificate.web.domain_validation_options).resource_record_value, ".")
  ttl     = 300
  proxied = false
}

resource "aws_acm_certificate_validation" "web" {
  provider                = aws.us_east_1
  certificate_arn         = aws_acm_certificate.web.arn
  validation_record_fqdns = [cloudflare_dns_record.web_certificate_validation.name]
}
