# The users of the web UI. Nobody can sign up: an administrator of the AWS
# account makes each user and puts it in a group.
resource "aws_cognito_user_pool" "this" {
  name                = local.name
  deletion_protection = "ACTIVE"
  mfa_configuration   = "ON"
  software_token_mfa_configuration {
    enabled = true
  }
  admin_create_user_config {
    allow_admin_create_user_only = true
  }
  password_policy {
    minimum_length                   = 12
    require_lowercase                = true
    require_numbers                  = true
    require_symbols                  = false
    require_uppercase                = true
    temporary_password_validity_days = 7
  }
  account_recovery_setting {
    recovery_mechanism {
      name     = "admin_only"
      priority = 1
    }
  }
  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_cognito_user_pool_domain" "this" {
  domain       = "${local.name}-${var.aws_account_id}"
  user_pool_id = aws_cognito_user_pool.this.id
}

# A public client: the web UI is static files and keeps no secret, so it signs
# in with PKCE.
resource "aws_cognito_user_pool_client" "web" {
  name                                 = "web"
  user_pool_id                         = aws_cognito_user_pool.this.id
  generate_secret                      = false
  allowed_oauth_flows_user_pool_client = true
  allowed_oauth_flows                  = ["code"]
  allowed_oauth_scopes                 = ["openid", "profile"]
  supported_identity_providers         = local.google ? ["COGNITO", "Google"] : ["COGNITO"]
  depends_on                           = [aws_cognito_identity_provider.google]
  explicit_auth_flows                  = ["ALLOW_REFRESH_TOKEN_AUTH"]
  callback_urls                        = ["https://${data.terraform_remote_state.foundation.outputs.web_domain_name}/"]
  logout_urls                          = ["https://${data.terraform_remote_state.foundation.outputs.web_domain_name}/"]
  prevent_user_existence_errors        = "ENABLED"
  enable_token_revocation              = true
  access_token_validity                = 60
  id_token_validity                    = 60
  refresh_token_validity               = 1
  token_validity_units {
    access_token  = "minutes"
    id_token      = "minutes"
    refresh_token = "days"
  }
}

# The roles of docs/spec/00-overview.md. backend/api.go reads the group names.
resource "aws_cognito_user_group" "this" {
  for_each     = toset(["admin", "approver", "viewer"])
  name         = each.key
  user_pool_id = aws_cognito_user_pool.this.id
}
