resource "aws_ecs_cluster" "katana" {
  name = "katana"
}

resource "aws_cloudwatch_log_group" "server" {
  name              = "/katana/server"
  retention_in_days = 30
}

# What ../service needs to know. It reads this instead of this configuration's
# state, so CI never has to see that.
resource "aws_ssm_parameter" "service" {
  name        = "/katana/service"
  description = "For infra/ecs/service: where the server runs"
  type        = "String"
  value = jsonencode({
    cluster        = aws_ecs_cluster.katana.name
    subnets        = aws_subnet.public[*].id
    security_group = aws_security_group.server.id
    target_group   = aws_lb_target_group.server.arn
    port           = local.port
    log_group      = aws_cloudwatch_log_group.server.name
    execution_role = aws_iam_role.execution.arn
    task_role      = aws_iam_role.task.arn
    issuer_url     = "https://${var.domain}"
    redis_url      = "rediss://${aws_elasticache_replication_group.redis.primary_endpoint_address}:6379/0"
    secrets        = { for name in local.secrets : name => "${local.arn}/${name}" }
  })
}
