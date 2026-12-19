locals {
  # Where `claude setup-token` of the web UI leaves the token.
  claude_token_parameter = "/guardrake/${var.env}/claude-token"
}

data "aws_ecr_image" "backend" {
  repository_name = local.foundation.ecr_repository_name
  image_tag       = var.image_tag
}

resource "aws_cloudwatch_log_group" "function" {
  for_each          = toset(["ingest", "worker", "api", "repo", "login"])
  name              = "/aws/lambda/${local.name}-${each.key}"
  retention_in_days = 7
}

resource "aws_iam_role_policy" "ingest" {
  name = "app"
  role = local.foundation.ingest_role.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.function["ingest"].arn}:*"
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"]
        Resource = local.data.table.arn
      },
      {
        Effect   = "Allow"
        Action   = "states:StartExecution"
        Resource = aws_sfn_state_machine.task.arn
      },
      {
        Effect   = "Allow"
        Action   = ["states:SendTaskSuccess", "states:SendTaskFailure"]
        Resource = "*"
      },
      {
        Effect   = "Allow"
        Action   = "s3:PutObject"
        Resource = "${local.data.bucket.arn}/artifacts/*"
      },
      {
        Effect = "Allow"
        Action = "ssm:GetParameter"
        Resource = [
          "${local.parameters}/github-webhook-secret",
          "${local.parameters}/slack-signing-secret",
          "${local.parameters}/github-app-private-key",
        ]
      },
    ]
  })
}

# No GitHub credential: the worker runs what the models write. The one parameter
# is the token of Claude, which Claude Code in the sandbox needs.
resource "aws_iam_role_policy" "worker" {
  name = "app"
  role = local.foundation.worker_role.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.function["worker"].arn}:*"
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem"]
        Resource = local.data.table.arn
      },
      {
        Effect   = "Allow"
        Action   = "ssm:GetParameter"
        Resource = "${local.parameters}/claude-token"
      },
      {
        Effect   = "Allow"
        Action   = ["sqs:ReceiveMessage", "sqs:DeleteMessage", "sqs:GetQueueAttributes", "sqs:ChangeMessageVisibility"]
        Resource = local.data.queue.arn
      },
      {
        Effect   = "Allow"
        Action   = "s3:GetObject"
        Resource = "${local.data.bucket.arn}/workspaces/*"
      },
      {
        # The patch a revision starts from.
        Effect   = "Allow"
        Action   = "s3:GetObject"
        Resource = "${local.data.bucket.arn}/artifacts/*"
      },
      {
        Effect   = "Allow"
        Action   = "s3:PutObject"
        Resource = "${local.data.bucket.arn}/artifacts/*"
      },
      {
        Effect   = "Allow"
        Action   = ["states:SendTaskSuccess", "states:SendTaskFailure"]
        Resource = "*"
      },
    ]
  })
}

resource "aws_lambda_function" "ingest" {
  function_name = "${local.name}-ingest"
  role          = local.foundation.ingest_role.arn
  package_type  = "Image"
  image_uri     = data.aws_ecr_image.backend.image_uri
  architectures = ["arm64"]
  memory_size   = 512
  timeout       = 10
  environment {
    variables = {
      GUARDRAKE_ROLE           = "ingest"
      TABLE_NAME               = local.data.table.name
      BUCKET_NAME              = local.data.bucket.name
      STATE_MACHINE_ARN        = aws_sfn_state_machine.task.arn
      ALLOWED_REPOS            = join(",", var.allowed_repos)
      GITHUB_SECRET_PARAMETER  = "/guardrake/${var.env}/github-webhook-secret"
      SLACK_SECRET_PARAMETER   = "/guardrake/${var.env}/slack-signing-secret"
      GITHUB_APP_ID            = var.github_app_id
      GITHUB_APP_KEY_PARAMETER = "/guardrake/${var.env}/github-app-private-key"
      DAILY_TOKEN_LIMIT        = tostring(var.daily_token_limit)
    }
  }
  lifecycle {
    precondition {
      condition     = local.foundation.cloudflare_account_id == var.cloudflare_account_id
      error_message = "foundation was applied to another Cloudflare account."
    }
  }
  depends_on = [aws_iam_role_policy.ingest, aws_cloudwatch_log_group.function]
}

resource "aws_lambda_function" "worker" {
  function_name = "${local.name}-worker"
  role          = local.foundation.worker_role.arn
  package_type  = "Image"
  image_uri     = data.aws_ecr_image.backend.image_uri
  architectures = ["arm64"]
  # The guest takes 2048 MiB of it. 3008 MB is the most a new account may set;
  # raise the quota, then this and guestMemory, to give the guest more.
  memory_size                    = 3008
  timeout                        = 1800
  reserved_concurrent_executions = var.reserve_worker_concurrency ? var.worker_concurrency : -1
  ephemeral_storage {
    size = 10240
  }
  environment {
    variables = {
      GUARDRAKE_ROLE        = "worker"
      TABLE_NAME            = local.data.table.name
      BUCKET_NAME           = local.data.bucket.name
      GOOGLE_CLOUD_PROJECT  = local.foundation.google.project_id
      GOOGLE_TOKEN_AUDIENCE = local.foundation.google.audience
      GOOGLE_CREDENTIALS_CONFIG = jsonencode({
        type               = "external_account"
        audience           = "//${local.foundation.google.provider}"
        subject_token_type = "urn:ietf:params:oauth:token-type:jwt"
        token_url          = "https://sts.googleapis.com/v1/token"
        # Written by the function; see backend/lambda.go.
        credential_source = { file = "/tmp/guardrake-oidc-token" }
      })
      MODEL_ID       = var.model_id
      MODEL_LOCATION = var.model_location
      GUEST_IMAGE    = var.guest_image
      # Claude Code, in the image of the function.
      CLAUDE_DIR             = "/opt/claude"
      CLAUDE_MODEL           = var.claude_model
      CLAUDE_TOKEN_PARAMETER = local.claude_token_parameter
      TASK_TOKEN_LIMIT       = tostring(var.task_token_limit)
      DAILY_TOKEN_LIMIT      = tostring(var.daily_token_limit)
      TOKEN_PRICING_JSON     = var.token_pricing_json
    }
  }
  depends_on = [aws_iam_role_policy.worker, aws_cloudwatch_log_group.function]
}

resource "aws_lambda_event_source_mapping" "tasks" {
  event_source_arn        = local.data.queue.arn
  function_name           = aws_lambda_function.worker.arn
  batch_size              = 1
  function_response_types = ["ReportBatchItemFailures"]
  scaling_config {
    maximum_concurrency = var.worker_concurrency
  }
}

# The web API. It reads what tasks leave behind and takes the decisions of the
# user; it holds no credential of a repository.
resource "aws_iam_role_policy" "api" {
  name = "app"
  role = local.foundation.api_role.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.function["api"].arn}:*"
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:Scan", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"]
        Resource = local.data.table.arn
      },
      {
        Effect   = "Allow"
        Action   = "s3:GetObject"
        Resource = "${local.data.bucket.arn}/artifacts/*"
      },
      {
        # So that a file that has expired reads as missing, not as denied. A
        # condition on the prefix would not apply to a read of one object.
        Effect   = "Allow"
        Action   = "s3:ListBucket"
        Resource = local.data.bucket.arn
      },
      {
        Effect   = "Allow"
        Action   = "states:StartExecution"
        Resource = aws_sfn_state_machine.task.arn
      },
      {
        Effect   = "Allow"
        Action   = ["states:SendTaskSuccess", "states:SendTaskFailure"]
        Resource = "*"
      },
      {
        Effect   = "Allow"
        Action   = "lambda:InvokeFunction"
        Resource = aws_lambda_function.login.arn
      },
      {
        # Logging out. The token is never read here.
        Effect   = "Allow"
        Action   = "ssm:DeleteParameter"
        Resource = "${local.parameters}/claude-token"
      },
    ]
  })
}

# The one function with the key of the GitHub App. It runs nothing of a
# repository.
resource "aws_iam_role_policy" "repo" {
  name = "app"
  role = local.foundation.repo_role.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.function["repo"].arn}:*"
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem"]
        Resource = local.data.table.arn
      },
      {
        Effect   = "Allow"
        Action   = "s3:GetObject"
        Resource = "${local.data.bucket.arn}/artifacts/*"
      },
      {
        Effect   = "Allow"
        Action   = "s3:PutObject"
        Resource = "${local.data.bucket.arn}/workspaces/*"
      },
      {
        Effect   = "Allow"
        Action   = "ssm:GetParameter"
        Resource = "${local.parameters}/github-app-private-key"
      },
    ]
  })
}

resource "aws_lambda_function" "api" {
  function_name = "${local.name}-api"
  role          = local.foundation.api_role.arn
  package_type  = "Image"
  image_uri     = data.aws_ecr_image.backend.image_uri
  architectures = ["arm64"]
  memory_size   = 512
  timeout       = 29
  environment {
    variables = {
      GUARDRAKE_ROLE    = "api"
      TABLE_NAME        = local.data.table.name
      BUCKET_NAME       = local.data.bucket.name
      STATE_MACHINE_ARN = aws_sfn_state_machine.task.arn
      ALLOWED_REPOS     = join(",", var.allowed_repos)
      MODEL_ID          = var.model_id
      MODEL_LOCATION    = var.model_location
      GUEST_IMAGE       = var.guest_image
      GITHUB_APP_ID     = var.github_app_id

      LOGIN_FUNCTION         = aws_lambda_function.login.function_name
      CLAUDE_TOKEN_PARAMETER = local.claude_token_parameter
    }
  }
  depends_on = [aws_iam_role_policy.api, aws_cloudwatch_log_group.function]
}

resource "aws_lambda_function" "repo" {
  function_name = "${local.name}-repo"
  role          = local.foundation.repo_role.arn
  package_type  = "Image"
  image_uri     = data.aws_ecr_image.backend.image_uri
  architectures = ["arm64"]
  memory_size   = 1024
  timeout       = 600
  ephemeral_storage {
    size = 4096
  }
  environment {
    variables = {
      GUARDRAKE_ROLE           = "repo"
      TABLE_NAME               = local.data.table.name
      BUCKET_NAME              = local.data.bucket.name
      ALLOWED_REPOS            = join(",", var.allowed_repos)
      GITHUB_APP_ID            = var.github_app_id
      GITHUB_APP_KEY_PARAMETER = "/guardrake/${var.env}/github-app-private-key"
    }
  }
  depends_on = [aws_iam_role_policy.repo, aws_cloudwatch_log_group.function]
}

resource "aws_iam_role_policy" "login" {
  name = "app"
  role = local.foundation.login_role.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.function["login"].arn}:*"
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:PutItem"]
        Resource = local.data.table.arn
      },
      {
        Effect   = "Allow"
        Action   = "ssm:PutParameter"
        Resource = "${local.parameters}/claude-token"
      },
    ]
  })
}

# Runs `claude setup-token` in a guest while the user authorizes in a browser.
resource "aws_lambda_function" "login" {
  function_name = "${local.name}-login"
  role          = local.foundation.login_role.arn
  package_type  = "Image"
  image_uri     = data.aws_ecr_image.backend.image_uri
  architectures = ["arm64"]
  # The guest takes 2 GiB of it. 3008 MB is the most a new account may set.
  memory_size = 3008
  timeout     = 720
  environment {
    variables = {
      GUARDRAKE_ROLE         = "login"
      TABLE_NAME             = local.data.table.name
      GUEST_IMAGE            = var.guest_image
      CLAUDE_DIR             = "/opt/claude"
      CLAUDE_TOKEN_PARAMETER = local.claude_token_parameter
    }
  }
  depends_on = [aws_iam_role_policy.login, aws_cloudwatch_log_group.function]
}

# A login that failed is started again by the user, not by Lambda.
resource "aws_lambda_function_event_invoke_config" "login" {
  function_name          = aws_lambda_function.login.function_name
  maximum_retry_attempts = 0
}
