# SNS checks iam:PassRole on the log role at creation; a role created seconds ago is rejected as unauthorized.
resource "time_sleep" "sns_delivery_log_role" {
  create_duration = "15s"
  depends_on      = [aws_iam_role_policy.sns_delivery_log]
  triggers        = { role_arn = aws_iam_role.sns_delivery_log.arn }
}

resource "aws_sns_platform_application" "ios" {
  name                         = "kaeruyo-ios"
  platform                     = "APNS_SANDBOX"
  platform_credential          = file(var.apns_key_path)
  platform_principal           = var.apns_key_id
  apple_platform_team_id       = var.apple_team_id
  apple_platform_bundle_id     = var.ios_bundle_id
  success_feedback_role_arn    = time_sleep.sns_delivery_log_role.triggers["role_arn"]
  failure_feedback_role_arn    = time_sleep.sns_delivery_log_role.triggers["role_arn"]
  success_feedback_sample_rate = "100"
}

# TestFlight builds get production APNs tokens; the .p8 key is valid for both environments.
resource "aws_sns_platform_application" "ios_production" {
  name                         = "kaeruyo-ios-production"
  platform                     = "APNS"
  platform_credential          = file(var.apns_key_path)
  platform_principal           = var.apns_key_id
  apple_platform_team_id       = var.apple_team_id
  apple_platform_bundle_id     = var.ios_bundle_id
  success_feedback_role_arn    = time_sleep.sns_delivery_log_role.triggers["role_arn"]
  failure_feedback_role_arn    = time_sleep.sns_delivery_log_role.triggers["role_arn"]
  success_feedback_sample_rate = "100"
}

# JSON credential selects FCM HTTP v1 token auth; the legacy API key path is gone.
resource "aws_sns_platform_application" "android" {
  name                         = "kaeruyo-android"
  platform                     = "GCM"
  platform_credential          = file(var.fcm_service_account_path)
  success_feedback_role_arn    = time_sleep.sns_delivery_log_role.triggers["role_arn"]
  failure_feedback_role_arn    = time_sleep.sns_delivery_log_role.triggers["role_arn"]
  success_feedback_sample_rate = "100"
}

resource "aws_iam_role" "sns_delivery_log" {
  name = "kaeruyo-sns-delivery-log"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "sns.amazonaws.com" }
      Action    = "sts:AssumeRole"
      Condition = { StringEquals = { "aws:SourceAccount" = data.aws_caller_identity.current.account_id } }
    }]
  })
}

resource "aws_iam_role_policy" "sns_delivery_log" {
  role = aws_iam_role.sns_delivery_log.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect = "Allow"
      Action = [
        "logs:CreateLogGroup",
        "logs:CreateLogStream",
        "logs:PutLogEvents",
        "logs:PutMetricFilter",
        "logs:PutRetentionPolicy",
      ]
      Resource = "arn:aws:logs:${var.region}:${data.aws_caller_identity.current.account_id}:log-group:sns/*"
    }]
  })
}

# SNS creates the delivery log groups on first delivery with no retention, so create them first with one.
locals {
  sns_log_prefix = "sns/${var.region}/${data.aws_caller_identity.current.account_id}/app"
  sns_log_groups = {
    ios              = "${local.sns_log_prefix}/APNS_SANDBOX/kaeruyo-ios"
    ios-failure      = "${local.sns_log_prefix}/APNS_SANDBOX/kaeruyo-ios/Failure"
    ios-prod         = "${local.sns_log_prefix}/APNS/kaeruyo-ios-production"
    ios-prod-failure = "${local.sns_log_prefix}/APNS/kaeruyo-ios-production/Failure"
    android          = "${local.sns_log_prefix}/GCM/kaeruyo-android"
    android-failure  = "${local.sns_log_prefix}/GCM/kaeruyo-android/Failure"
  }
}

resource "aws_cloudwatch_log_group" "sns_delivery" {
  for_each          = local.sns_log_groups
  name              = each.value
  retention_in_days = 14
}
