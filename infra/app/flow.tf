# Task orchestration state machine (Step Functions Standard).
resource "aws_cloudwatch_log_group" "flow" {
  name              = "/aws/vendedlogs/states/${local.name}-task"
  retention_in_days = 7
}

resource "aws_iam_role" "flow" {
  name = "${local.name}-flow"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "states.amazonaws.com" }
      Action    = "sts:AssumeRole"
      Condition = { StringEquals = { "aws:SourceAccount" = var.aws_account_id } }
    }]
  })
}

resource "aws_iam_role_policy" "flow" {
  name = "app"
  role = aws_iam_role.flow.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = "lambda:InvokeFunction"
        Resource = aws_lambda_function.repo.arn
      },
      {
        Effect   = "Allow"
        Action   = "sqs:SendMessage"
        Resource = local.data.queue.arn
      },
      {
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:UpdateItem"]
        Resource = local.data.table.arn
      },
      {
        Effect = "Allow"
        Action = [
          "logs:CreateLogDelivery",
          "logs:GetLogDelivery",
          "logs:UpdateLogDelivery",
          "logs:DeleteLogDelivery",
          "logs:ListLogDeliveries",
          "logs:PutResourcePolicy",
          "logs:DescribeResourcePolicies",
          "logs:DescribeLogGroups",
        ]
        Resource = "*"
      },
    ]
  })
}

resource "aws_sfn_state_machine" "task" {
  name     = "${local.name}-task"
  role_arn = aws_iam_role.flow.arn
  type     = "STANDARD"

  definition = templatefile("${path.module}/flow.asl.json.tftpl", {
    repo_function_arn = aws_lambda_function.repo.arn
    tasks_queue_url   = local.data.queue.url
    table_name        = local.data.table.name
  })

  logging_configuration {
    log_destination        = "${aws_cloudwatch_log_group.flow.arn}:*"
    include_execution_data = false
    level                  = "ERROR"
  }

  depends_on = [aws_iam_role_policy.flow, aws_cloudwatch_log_group.flow]
}
