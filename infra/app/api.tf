resource "aws_apigatewayv2_api" "this" {
  name          = local.name
  protocol_type = "HTTP"
  # The API is reached by its domain only.
  disable_execute_api_endpoint = true
}

resource "aws_apigatewayv2_integration" "ingest" {
  api_id                 = aws_apigatewayv2_api.this.id
  integration_type       = "AWS_PROXY"
  integration_uri        = aws_lambda_function.ingest.invoke_arn
  payload_format_version = "2.0"
}

resource "aws_apigatewayv2_route" "this" {
  # Webhooks are verified by their signature. /tasks, the request of the web UI,
  # takes IAM credentials until the UI and its sign-in are decided.
  for_each = {
    "POST /webhooks/github" = "NONE"
    "POST /webhooks/slack"  = "NONE"
    "POST /tasks"           = "AWS_IAM"
  }
  api_id             = aws_apigatewayv2_api.this.id
  route_key          = each.key
  authorization_type = each.value
  target             = "integrations/${aws_apigatewayv2_integration.ingest.id}"
}

resource "aws_apigatewayv2_stage" "default" {
  api_id      = aws_apigatewayv2_api.this.id
  name        = "$default"
  auto_deploy = true
  default_route_settings {
    throttling_burst_limit = 10
    throttling_rate_limit  = 5
  }
}

resource "aws_lambda_permission" "api" {
  statement_id  = "api-gateway"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.ingest.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_apigatewayv2_api.this.execution_arn}/*"
}

resource "aws_apigatewayv2_domain_name" "this" {
  domain_name = local.foundation.domain_name
  domain_name_configuration {
    certificate_arn = local.foundation.certificate_arn
    endpoint_type   = "REGIONAL"
    security_policy = "TLS_1_2"
  }
}

resource "aws_apigatewayv2_api_mapping" "this" {
  api_id      = aws_apigatewayv2_api.this.id
  domain_name = aws_apigatewayv2_domain_name.this.id
  stage       = aws_apigatewayv2_stage.default.id
}

resource "cloudflare_dns_record" "api" {
  zone_id = local.foundation.cloudflare_zone_id
  name    = local.foundation.domain_name
  type    = "CNAME"
  content = aws_apigatewayv2_domain_name.this.domain_name_configuration[0].target_domain_name
  ttl     = 300
  proxied = false
}
