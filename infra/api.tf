resource "aws_api_gateway_rest_api" "kaeruyo" {
  name = "kaeruyo"
  endpoint_configuration {
    types = ["REGIONAL"]
  }
}

locals {
  routes = toset(["devices", "kaeruyo"])
}

resource "aws_api_gateway_resource" "route" {
  for_each    = local.routes
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  parent_id   = aws_api_gateway_rest_api.kaeruyo.root_resource_id
  path_part   = each.key
}

resource "aws_api_gateway_method" "post" {
  for_each         = local.routes
  rest_api_id      = aws_api_gateway_rest_api.kaeruyo.id
  resource_id      = aws_api_gateway_resource.route[each.key].id
  http_method      = "POST"
  authorization    = "NONE"
  api_key_required = true
}

resource "aws_api_gateway_integration" "post" {
  for_each                = local.routes
  rest_api_id             = aws_api_gateway_rest_api.kaeruyo.id
  resource_id             = aws_api_gateway_resource.route[each.key].id
  http_method             = aws_api_gateway_method.post[each.key].http_method
  type                    = "AWS_PROXY"
  integration_http_method = "POST"
  uri                     = aws_lambda_function.api.invoke_arn
}

resource "aws_api_gateway_deployment" "kaeruyo" {
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  triggers = {
    redeploy = sha1(jsonencode([aws_api_gateway_method.post, aws_api_gateway_integration.post]))
  }
  lifecycle {
    create_before_destroy = true
  }
}

resource "aws_api_gateway_stage" "prod" {
  rest_api_id   = aws_api_gateway_rest_api.kaeruyo.id
  deployment_id = aws_api_gateway_deployment.kaeruyo.id
  stage_name    = "prod"
}

resource "aws_api_gateway_api_key" "app" {
  name = "kaeruyo-app"
}

resource "aws_api_gateway_usage_plan" "app" {
  name = "kaeruyo-app"
  api_stages {
    api_id = aws_api_gateway_rest_api.kaeruyo.id
    stage  = aws_api_gateway_stage.prod.stage_name
  }
  throttle_settings {
    rate_limit  = 1
    burst_limit = 5
  }
  quota_settings {
    limit  = 1000
    period = "DAY"
  }
}

resource "aws_api_gateway_usage_plan_key" "app" {
  key_id        = aws_api_gateway_api_key.app.id
  key_type      = "API_KEY"
  usage_plan_id = aws_api_gateway_usage_plan.app.id
}
