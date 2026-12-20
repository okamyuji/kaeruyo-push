data "archive_file" "lambda" {
  type        = "zip"
  source_file = "${path.module}/build/bootstrap"
  output_path = "${path.module}/build/lambda.zip"
}

resource "aws_cloudwatch_log_group" "lambda" {
  name              = "/aws/lambda/kaeruyo-api"
  retention_in_days = 14
}

resource "aws_lambda_function" "api" {
  function_name    = "kaeruyo-api"
  role             = aws_iam_role.lambda.arn
  runtime          = "provided.al2023"
  architectures    = ["arm64"]
  handler          = "bootstrap"
  filename         = data.archive_file.lambda.output_path
  source_code_hash = data.archive_file.lambda.output_base64sha256
  timeout          = 10
  environment {
    variables = {
      TABLE_NAME       = aws_dynamodb_table.kaeruyo.name
      IOS_APP_ARN      = aws_sns_platform_application.ios.arn
      IOS_PROD_APP_ARN = aws_sns_platform_application.ios_production.arn
      ANDROID_APP_ARN  = aws_sns_platform_application.android.arn
    }
  }
  depends_on = [aws_cloudwatch_log_group.lambda]
}

resource "aws_iam_role" "lambda" {
  name = "kaeruyo-api-lambda"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "lambda.amazonaws.com" }
      Action    = "sts:AssumeRole"
    }]
  })
}

resource "aws_iam_role_policy" "lambda" {
  role = aws_iam_role.lambda.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        # SNS authorizes endpoint calls, Publish to an endpoint included, against the platform application ARN.
        Effect   = "Allow"
        Action   = ["sns:CreatePlatformEndpoint", "sns:GetEndpointAttributes", "sns:SetEndpointAttributes", "sns:Publish"]
        Resource = [aws_sns_platform_application.ios.arn, aws_sns_platform_application.ios_production.arn, aws_sns_platform_application.android.arn]
      },
      {
        # TransactWriteItems is authorized per item action, so it needs no permission of its own.
        Effect   = "Allow"
        Action   = ["dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem", "dynamodb:BatchGetItem", "dynamodb:ConditionCheckItem"]
        Resource = aws_dynamodb_table.kaeruyo.arn
      },
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.lambda.arn}:*"
      },
    ]
  })
}

resource "aws_lambda_permission" "apigw" {
  statement_id  = "AllowApiGateway"
  action        = "lambda:InvokeFunction"
  function_name = aws_lambda_function.api.function_name
  principal     = "apigateway.amazonaws.com"
  source_arn    = "${aws_api_gateway_rest_api.kaeruyo.execution_arn}/*/*/*"
}
