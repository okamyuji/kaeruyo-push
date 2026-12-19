data "archive_file" "lambda" {
  type        = "zip"
  source_file = "${path.module}/../backend/handler.py"
  output_path = "${path.module}/build/lambda.zip"
}

resource "aws_cloudwatch_log_group" "lambda" {
  name              = "/aws/lambda/kaeruyo-api"
  retention_in_days = 14
}

resource "aws_lambda_function" "api" {
  function_name    = "kaeruyo-api"
  role             = aws_iam_role.lambda.arn
  runtime          = "python3.15"
  handler          = "handler.lambda_handler"
  filename         = data.archive_file.lambda.output_path
  source_code_hash = data.archive_file.lambda.output_base64sha256
  timeout          = 10
  environment {
    variables = {
      TOPIC_ARN       = aws_sns_topic.kaeruyo.arn
      IOS_APP_ARN     = aws_sns_platform_application.ios.arn
      ANDROID_APP_ARN = aws_sns_platform_application.android.arn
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

locals {
  endpoint_arns = [
    for app in [aws_sns_platform_application.ios, aws_sns_platform_application.android] :
    "${replace(app.arn, ":app/", ":endpoint/")}/*"
  ]
}

resource "aws_iam_role_policy" "lambda" {
  role = aws_iam_role.lambda.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = "sns:CreatePlatformEndpoint"
        Resource = [aws_sns_platform_application.ios.arn, aws_sns_platform_application.android.arn]
      },
      {
        Effect   = "Allow"
        Action   = ["sns:GetEndpointAttributes", "sns:SetEndpointAttributes"]
        Resource = local.endpoint_arns
      },
      {
        Effect   = "Allow"
        Action   = ["sns:Subscribe", "sns:Publish"]
        Resource = aws_sns_topic.kaeruyo.arn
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
  source_arn    = "${aws_api_gateway_rest_api.kaeruyo.execution_arn}/*/POST/*"
}
