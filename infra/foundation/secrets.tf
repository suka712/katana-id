# Secrets live in SSM Parameter Store and nowhere else: "ephemeral" and "_wo"
# keep the values out of Terraform's state and plans. ECS reads them when it
# starts a task.
#
# DB_URL and RESEND_API_KEY come from Neon and Resend, so a person puts them
# there (README.md). Terraform makes the other two. To change one, raise its
# version, apply, and deploy.

locals {
  secrets = ["DB_URL", "RESEND_API_KEY", "SIGNING_SECRET", "REDIS_PASSWORD"]
  arn     = "arn:aws:ssm:${var.region}:${data.aws_caller_identity.current.account_id}:parameter/katana"
}

data "aws_caller_identity" "current" {}

ephemeral "random_password" "signing_secret" {
  length  = 48
  special = false
}

# Every token signing key follows from this one. Changing it ends all live
# tokens, which last five minutes at most.
resource "aws_ssm_parameter" "signing_secret" {
  name             = "/katana/SIGNING_SECRET"
  description      = "Katana's token signing keys follow from this"
  type             = "SecureString"
  value_wo         = ephemeral.random_password.signing_secret.result
  value_wo_version = 1
}

ephemeral "random_password" "redis" {
  length  = 48
  special = false
}

resource "aws_ssm_parameter" "redis_password" {
  name             = "/katana/REDIS_PASSWORD"
  description      = "Katana's Redis"
  type             = "SecureString"
  value_wo         = ephemeral.random_password.redis.result
  value_wo_version = 1
}

# Redis gets its password from the parameter, not from the generator above,
# which makes a new one each run: if an apply stops halfway, they still agree.
ephemeral "aws_ssm_parameter" "redis_password" {
  arn = aws_ssm_parameter.redis_password.arn
}
