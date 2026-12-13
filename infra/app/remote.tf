locals {
  name       = "guardrake-${var.env}"
  parameters = "arn:aws:ssm:${var.aws_region}:${var.aws_account_id}:parameter/guardrake/${var.env}"
  foundation = data.terraform_remote_state.foundation.outputs
  data       = data.terraform_remote_state.data.outputs
}

data "terraform_remote_state" "foundation" {
  backend = "s3"
  config = {
    bucket              = var.state_bucket
    key                 = "${var.env}/foundation.tfstate"
    region              = var.aws_region
    allowed_account_ids = [var.aws_account_id]
  }
}

data "terraform_remote_state" "data" {
  backend = "s3"
  config = {
    bucket              = var.state_bucket
    key                 = "${var.env}/data.tfstate"
    region              = var.aws_region
    allowed_account_ids = [var.aws_account_id]
  }
}
