# The API server on ECS Fargate: what changes with each deploy. CI could
# apply it (../foundation has a role for that); everything it stands on is in ../foundation.

data "aws_ssm_parameter" "foundation" {
  name = "/katana/service"
}

locals {
  foundation = jsondecode(nonsensitive(data.aws_ssm_parameter.foundation.value)) # ids and names, no secrets
}

resource "aws_ecs_task_definition" "server" {
  family                   = "katana-server"
  requires_compatibilities = ["FARGATE"]
  network_mode             = "awsvpc"
  cpu                      = 256
  memory                   = 512
  execution_role_arn       = local.foundation.execution_role
  task_role_arn            = local.foundation.task_role

  runtime_platform {
    operating_system_family = "LINUX"
    cpu_architecture        = "X86_64" # what GitLab's runners build
  }

  container_definitions = jsonencode([{
    name                   = "server"
    image                  = "registry.gitlab.com/nauri/katana-id/server:${var.image_tag}"
    essential              = true
    readonlyRootFilesystem = true
    stopTimeout            = 20 # the server finishes its requests in 10 s

    portMappings = [{ containerPort = local.foundation.port, protocol = "tcp" }]

    environment = [for name, value in {
      PORT            = tostring(local.foundation.port)
      ALLOWED_ORIGINS = join(",", var.allowed_origins)
      ISSUER_URL      = local.foundation.issuer_url
      REDIS_URL       = local.foundation.redis_url
      TRUSTED_PROXIES = "1" # the load balancer
    } : { name = name, value = value }]

    secrets = [for name, arn in local.foundation.secrets : { name = name, valueFrom = arn }]

    logConfiguration = {
      logDriver = "awslogs"
      options = {
        awslogs-group         = local.foundation.log_group
        awslogs-region        = var.region
        awslogs-stream-prefix = "server"
      }
    }
  }])
}

resource "aws_ecs_service" "server" {
  name            = "katana-server"
  cluster         = local.foundation.cluster
  task_definition = aws_ecs_task_definition.server.arn
  launch_type     = "FARGATE"
  desired_count   = var.replicas.min

  network_configuration {
    subnets          = local.foundation.subnets
    security_groups  = [local.foundation.security_group]
    assign_public_ip = true # the way out; nothing gets in but the load balancer
  }

  load_balancer {
    target_group_arn = local.foundation.target_group
    container_name   = "server"
    container_port   = local.foundation.port
  }

  # New tasks have to be healthy before old ones stop. If they never are, ECS
  # goes back to the last version, and the apply (so the deploy job) fails.
  deployment_minimum_healthy_percent = 100
  deployment_maximum_percent         = 200
  health_check_grace_period_seconds  = 60 # migrations run at start-up
  wait_for_steady_state              = true

  deployment_circuit_breaker {
    enable   = true
    rollback = true
  }

  lifecycle {
    ignore_changes = [desired_count] # autoscaling's
  }

  timeouts {
    create = "15m"
    update = "15m"
  }
}

resource "aws_appautoscaling_target" "server" {
  service_namespace  = "ecs"
  scalable_dimension = "ecs:service:DesiredCount"
  resource_id        = "service/${local.foundation.cluster}/${aws_ecs_service.server.name}"
  min_capacity       = var.replicas.min
  max_capacity       = var.replicas.max
}

resource "aws_appautoscaling_policy" "cpu" {
  name               = "katana-server-cpu"
  policy_type        = "TargetTrackingScaling"
  service_namespace  = aws_appautoscaling_target.server.service_namespace
  scalable_dimension = aws_appautoscaling_target.server.scalable_dimension
  resource_id        = aws_appautoscaling_target.server.resource_id

  target_tracking_scaling_policy_configuration {
    target_value = 60

    predefined_metric_specification {
      predefined_metric_type = "ECSServiceAverageCPUUtilization"
    }
  }
}

output "image" {
  value = "registry.gitlab.com/nauri/katana-id/server:${var.image_tag}"
}
