resource "aws_api_gateway_rest_api" "kaeruyo" {
  name = "kaeruyo"
  endpoint_configuration {
    types = ["REGIONAL"]
  }
}

# Each resource is keyed by its full path; parent is the path without the last segment.
locals {
  resources = {
    "devices"                   = { parent = "", part = "devices" }
    "invites"                   = { parent = "", part = "invites" }
    "invites/{code}"            = { parent = "invites", part = "{code}" }
    "invites/{code}/join"       = { parent = "invites/{code}", part = "join" }
    "group"                     = { parent = "", part = "group" }
    "group/leave"               = { parent = "group", part = "leave" }
    "group/members"             = { parent = "group", part = "members" }
    "group/members/{id}"        = { parent = "group/members", part = "{id}" }
    "group/members/{id}/remove" = { parent = "group/members/{id}", part = "remove" }
    "notifications"             = { parent = "", part = "notifications" }
  }
  methods = {
    "POST devices"                   = "devices"
    "POST invites"                   = "invites"
    "GET invites/{code}"             = "invites/{code}"
    "POST invites/{code}/join"       = "invites/{code}/join"
    "GET group"                      = "group"
    "POST group/leave"               = "group/leave"
    "POST group/members/{id}/remove" = "group/members/{id}/remove"
    "POST notifications"             = "notifications"
  }
}

resource "aws_api_gateway_resource" "level1" {
  for_each    = { for k, v in local.resources : k => v if v.parent == "" }
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  parent_id   = aws_api_gateway_rest_api.kaeruyo.root_resource_id
  path_part   = each.value.part
}

resource "aws_api_gateway_resource" "level2" {
  for_each    = { for k, v in local.resources : k => v if length(split("/", k)) == 2 }
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  parent_id   = aws_api_gateway_resource.level1[each.value.parent].id
  path_part   = each.value.part
}

resource "aws_api_gateway_resource" "level3" {
  for_each    = { for k, v in local.resources : k => v if length(split("/", k)) == 3 }
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  parent_id   = aws_api_gateway_resource.level2[each.value.parent].id
  path_part   = each.value.part
}

resource "aws_api_gateway_resource" "level4" {
  for_each    = { for k, v in local.resources : k => v if length(split("/", k)) == 4 }
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  parent_id   = aws_api_gateway_resource.level3[each.value.parent].id
  path_part   = each.value.part
}

locals {
  resource_ids = merge(
    { for k, r in aws_api_gateway_resource.level1 : k => r.id },
    { for k, r in aws_api_gateway_resource.level2 : k => r.id },
    { for k, r in aws_api_gateway_resource.level3 : k => r.id },
    { for k, r in aws_api_gateway_resource.level4 : k => r.id },
  )
}

resource "aws_api_gateway_method" "route" {
  for_each         = local.methods
  rest_api_id      = aws_api_gateway_rest_api.kaeruyo.id
  resource_id      = local.resource_ids[each.value]
  http_method      = split(" ", each.key)[0]
  authorization    = "NONE"
  api_key_required = true
}

resource "aws_api_gateway_integration" "route" {
  for_each                = local.methods
  rest_api_id             = aws_api_gateway_rest_api.kaeruyo.id
  resource_id             = local.resource_ids[each.value]
  http_method             = aws_api_gateway_method.route[each.key].http_method
  type                    = "AWS_PROXY"
  integration_http_method = "POST"
  uri                     = aws_lambda_function.api.invoke_arn
}

resource "aws_api_gateway_deployment" "kaeruyo" {
  rest_api_id = aws_api_gateway_rest_api.kaeruyo.id
  triggers = {
    redeploy = sha1(jsonencode([aws_api_gateway_method.route, aws_api_gateway_integration.route]))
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
    rate_limit  = 2
    burst_limit = 10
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
