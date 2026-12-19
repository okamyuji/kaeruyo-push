output "api_url" {
  value = aws_api_gateway_stage.prod.invoke_url
}

output "api_key" {
  value     = aws_api_gateway_api_key.app.value
  sensitive = true
}

output "topic_arn" {
  value = aws_sns_topic.kaeruyo.arn
}
