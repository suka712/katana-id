variable "region" {
  description = "AWS region. Neon's database is in the same one."
  type        = string
  default     = "ap-southeast-1"
}

variable "domain" {
  description = "Where the API is served. Its certificate is for this name."
  type        = string
  default     = "api.katanaid.com"
}

variable "gitlab_project" {
  description = "The GitLab project whose main branch may deploy."
  type        = string
  default     = "nauri/katana-id"
}

variable "alert_email" {
  description = "Who hears of alarms. AWS sends a confirmation email first. Null: nobody."
  type        = string
  default     = null
}

variable "redis_node_type" {
  description = "Size of the Redis node. It holds rate limits and 15 minutes of revocations."
  type        = string
  default     = "cache.t4g.micro"
}
