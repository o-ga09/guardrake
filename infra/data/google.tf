# Sign-in with a Google account, kept off until the OAuth client exists.
#
# The secret of the client is not a variable: the operator puts it in SSM, as
# for the other secrets, and it reaches this stack only as the state of the
# provider. A user who signs in with Google is made in the pool on the first
# sign-in, whatever allow_admin_create_user_only says. It can do nothing until
# an administrator puts it in a group: backend/api.go refuses a user of no group.
locals {
  google = var.google_client_id != ""
}

data "aws_ssm_parameter" "google_client_secret" {
  count           = local.google ? 1 : 0
  name            = "/guardrake/${var.env}/google-client-secret"
  with_decryption = true
}

resource "aws_cognito_identity_provider" "google" {
  count         = local.google ? 1 : 0
  user_pool_id  = aws_cognito_user_pool.this.id
  provider_name = "Google"
  provider_type = "Google"
  provider_details = {
    client_id        = var.google_client_id
    client_secret    = data.aws_ssm_parameter.google_client_secret[0].value
    authorize_scopes = "openid email profile"
  }
  attribute_mapping = {
    username = "sub"
    email    = "email"
    name     = "name"
    picture  = "picture"
  }
}
