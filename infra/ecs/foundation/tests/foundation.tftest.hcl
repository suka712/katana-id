# Runs without AWS: the provider is mocked, so this checks what the
# configuration asks for, not what AWS says to it.

mock_provider "aws" {
  mock_ephemeral "aws_ssm_parameter" {
    defaults = { value = "a-password-of-the-length-redis-takes" }
  }
  mock_data "aws_availability_zones" {
    defaults = { names = ["ap-southeast-1a", "ap-southeast-1b", "ap-southeast-1c"] }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_iam_openid_connect_provider" {
    defaults = { arn = "arn:aws:iam::123456789012:oidc-provider/gitlab.com" }
  }
  mock_resource "aws_iam_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/mock" }
  }
  mock_resource "aws_lb" {
    defaults = { arn = "arn:aws:elasticloadbalancing:ap-southeast-1:123456789012:loadbalancer/app/katana/1", arn_suffix = "app/katana/1" }
  }
  mock_resource "aws_lb_target_group" {
    defaults = { arn = "arn:aws:elasticloadbalancing:ap-southeast-1:123456789012:targetgroup/katana-server/1", arn_suffix = "targetgroup/katana-server/1" }
  }
  mock_resource "aws_acm_certificate" {
    defaults = { arn = "arn:aws:acm:ap-southeast-1:123456789012:certificate/1" }
  }
  mock_resource "aws_acm_certificate_validation" {
    defaults = { certificate_arn = "arn:aws:acm:ap-southeast-1:123456789012:certificate/1" }
  }
  mock_resource "aws_sns_topic" {
    defaults = { arn = "arn:aws:sns:ap-southeast-1:123456789012:katana-alarms" }
  }
  mock_resource "aws_cloudwatch_log_group" {
    defaults = { arn = "arn:aws:logs:ap-southeast-1:123456789012:log-group:/katana/server" }
  }
  mock_resource "aws_ssm_parameter" {
    defaults = { arn = "arn:aws:ssm:ap-southeast-1:123456789012:parameter/katana/mock" }
  }
  mock_resource "aws_elasticache_replication_group" {
    defaults = { primary_endpoint_address = "master.katana.cache.amazonaws.com" }
  }
}

mock_provider "random" {}

run "nobody_reaches_the_server_or_redis_from_outside" {
  assert {
    condition     = aws_vpc_security_group_ingress_rule.server_from_lb.cidr_ipv4 == null && aws_vpc_security_group_ingress_rule.server_from_lb.referenced_security_group_id == aws_security_group.lb.id
    error_message = "Only the load balancer may reach the server."
  }
  assert {
    condition     = aws_vpc_security_group_ingress_rule.redis_from_server.cidr_ipv4 == null && aws_vpc_security_group_ingress_rule.redis_from_server.referenced_security_group_id == aws_security_group.server.id
    error_message = "Only the server may reach Redis."
  }
  assert {
    condition     = toset(aws_elasticache_subnet_group.redis.subnet_ids) == toset(aws_subnet.private[*].id)
    error_message = "Redis belongs in the private subnets."
  }
  assert {
    condition     = length(distinct(aws_subnet.public[*].availability_zone)) == 2
    error_message = "Two zones, so that losing one leaves a replica."
  }
}

run "traffic_is_encrypted" {
  assert {
    condition     = aws_lb_listener.http.default_action[0].type == "redirect" && aws_lb_listener.https.protocol == "HTTPS"
    error_message = "Port 80 only redirects."
  }
  assert {
    condition     = aws_elasticache_replication_group.redis.transit_encryption_enabled && startswith(jsondecode(aws_ssm_parameter.service.value).redis_url, "rediss://")
    error_message = "Redis takes a password, so it has to be over TLS."
  }
}

run "secrets_stay_out_of_the_state" {
  assert {
    condition     = aws_ssm_parameter.signing_secret.value_wo_version == 1 && aws_ssm_parameter.redis_password.value_wo_version == 1 && aws_elasticache_replication_group.redis.auth_token == null
    error_message = "Write-only arguments keep them out."
  }
  # What infra/ecs/service gets is where the secrets are, not what they are.
  assert {
    condition     = alltrue([for name, arn in jsondecode(aws_ssm_parameter.service.value).secrets : arn == "arn:aws:ssm:ap-southeast-1:123456789012:parameter/katana/${name}"])
    error_message = "Secrets go by ARN."
  }
}

run "ci_can_only_deploy_from_main" {
  assert {
    condition     = jsondecode(aws_iam_role.ci.assume_role_policy).Statement[0].Condition.StringEquals["gitlab.com:sub"] == "project_path:nauri/katana-id:ref_type:branch:ref:main"
    error_message = "Another branch or project could deploy."
  }
  assert {
    condition = alltrue([
      for s in jsondecode(aws_iam_role_policy.ci.policy).Statement :
      s.Resource != "*" || contains(["LookAndRetire", "ItsScaling", "ScalingRoleOnFirstUse"], s.Sid)
    ])
    error_message = "A new permission for every resource: name the resource, or argue for it here."
  }
  assert {
    condition = alltrue(flatten([
      for s in jsondecode(aws_iam_role_policy.ci.policy).Statement : [for a in flatten([s.Action]) : !strcontains(a, "*")]
    ]))
    error_message = "Name each action."
  }
  assert {
    condition     = !strcontains(aws_iam_role_policy.ci.policy, "SIGNING_SECRET") && !strcontains(aws_iam_role_policy.ci.policy, "foundation.tfstate")
    error_message = "CI has no business with the secrets or the foundation."
  }
}

run "alarms_reach_someone_only_if_asked" {
  variables {
    alert_email = "ops@example.com"
  }
  assert {
    condition     = length(aws_sns_topic_subscription.email) == 1 && length(aws_cloudwatch_metric_alarm.alarm) == 5
    error_message = "Five alarms and one reader."
  }
  assert {
    condition     = aws_cloudwatch_metric_alarm.alarm["slow"].extended_statistic == "p99" && aws_cloudwatch_metric_alarm.alarm["slow"].statistic == null
    error_message = "CloudWatch takes percentiles as an extended statistic."
  }
}
