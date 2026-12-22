# Runs without AWS: the provider is mocked, so this checks what the
# configuration asks for, not what AWS says to it.

mock_provider "aws" {
  mock_data "aws_ssm_parameter" {
    defaults = {
      value = <<-JSON
        {
          "cluster": "katana", "subnets": ["subnet-1", "subnet-2"], "security_group": "sg-1",
          "target_group": "arn:aws:elasticloadbalancing:ap-southeast-1:123456789012:targetgroup/katana-server/1",
          "port": 8080, "log_group": "/katana/server",
          "execution_role": "arn:aws:iam::123456789012:role/katana-execution",
          "task_role": "arn:aws:iam::123456789012:role/katana-server",
          "issuer_url": "https://api.katanaid.com", "redis_url": "rediss://redis.example:6379/0",
          "secrets": {
            "DB_URL": "arn:aws:ssm:ap-southeast-1:123456789012:parameter/katana/DB_URL",
            "RESEND_API_KEY": "arn:aws:ssm:ap-southeast-1:123456789012:parameter/katana/RESEND_API_KEY",
            "SIGNING_SECRET": "arn:aws:ssm:ap-southeast-1:123456789012:parameter/katana/SIGNING_SECRET",
            "REDIS_PASSWORD": "arn:aws:ssm:ap-southeast-1:123456789012:parameter/katana/REDIS_PASSWORD"
          }
        }
      JSON
    }
  }
  mock_resource "aws_ecs_task_definition" {
    defaults = { arn = "arn:aws:ecs:ap-southeast-1:123456789012:task-definition/katana-server:1" }
  }
}

variables {
  image_tag = "1c8a7c94073a289ffb5c6931ed6ec82d3f5b485b"
}

run "runs_the_commit_it_was_given" {
  assert {
    condition     = jsondecode(aws_ecs_task_definition.server.container_definitions)[0].image == "registry.gitlab.com/nauri/katana-id/server:1c8a7c94073a289ffb5c6931ed6ec82d3f5b485b"
    error_message = "Wrong image."
  }
}

run "secrets_are_references" {
  assert {
    condition     = toset([for s in jsondecode(aws_ecs_task_definition.server.container_definitions)[0].secrets : s.name]) == toset(["DB_URL", "RESEND_API_KEY", "SIGNING_SECRET", "REDIS_PASSWORD"])
    error_message = "The server needs all four."
  }
  assert {
    condition = length(setintersection(
      [for e in jsondecode(aws_ecs_task_definition.server.container_definitions)[0].environment : e.name],
      [for s in jsondecode(aws_ecs_task_definition.server.container_definitions)[0].secrets : s.name],
    )) == 0
    error_message = "A secret is in the plain environment, for anyone who can read the task definition."
  }
}

run "a_bad_build_changes_nothing" {
  assert {
    condition     = aws_ecs_service.server.deployment_minimum_healthy_percent == 100 && aws_ecs_service.server.deployment_circuit_breaker[0].rollback && aws_ecs_service.server.wait_for_steady_state
    error_message = "Old tasks stay until new ones are healthy, and the job hears of it if they never are."
  }
}

run "never_fewer_than_two" {
  command = plan
  variables {
    replicas = { min = 1, max = 4 }
  }
  expect_failures = [var.replicas]
}

run "never_a_tag_that_moves" {
  command = plan
  variables {
    image_tag = "latest"
  }
  expect_failures = [var.image_tag]
}
