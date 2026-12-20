resource "aws_dynamodb_table" "kaeruyo" {
  name         = "kaeruyo"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"
  attribute {
    name = "pk"
    type = "S"
  }
  # Expired invites are removed lazily; the join condition still checks expiresAt itself.
  ttl {
    attribute_name = "ttl"
    enabled        = true
  }
}
