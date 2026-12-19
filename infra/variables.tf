variable "region" {
  type    = string
  default = "ap-northeast-1"
}

variable "apns_key_path" {
  type        = string
  description = "APNs認証キー(.p8)のパス"
}

variable "apns_key_id" {
  type        = string
  description = "APNs認証キーのKey ID(10文字)"
}

variable "apple_team_id" {
  type        = string
  description = "Apple DeveloperのTeam ID(10文字)"
}

variable "ios_bundle_id" {
  type    = string
  default = "work.okamyuji.kaeruyo"
}

variable "fcm_service_account_path" {
  type        = string
  description = "FCM送信用サービスアカウント鍵(JSON)のパス"
}
