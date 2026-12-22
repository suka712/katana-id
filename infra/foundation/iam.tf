locals {
  ecs_tasks = {
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ecs-tasks.amazonaws.com" }
      Condition = { StringEquals = { "aws:SourceAccount" = data.aws_caller_identity.current.account_id } }
    }]
  }
}

# ECS itself, starting a task: read the secrets, write the logs.
resource "aws_iam_role" "execution" {
  name               = "katana-execution"
  assume_role_policy = jsonencode(local.ecs_tasks)
}

resource "aws_iam_role_policy" "execution" {
  name = "start-tasks"
  role = aws_iam_role.execution.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect   = "Allow"
        Action   = "ssm:GetParameters"
        Resource = [for name in local.secrets : "${local.arn}/${name}"]
      },
      {
        Effect   = "Allow"
        Action   = ["logs:CreateLogStream", "logs:PutLogEvents"]
        Resource = "${aws_cloudwatch_log_group.server.arn}:*"
      },
    ]
  })
}

# The server: it never calls AWS, so it may do nothing.
resource "aws_iam_role" "task" {
  name               = "katana-server"
  assume_role_policy = jsonencode(local.ecs_tasks)
}

# GitLab CI, deploying ../service from main. It gets in with GitLab's OIDC
# token, so there are no keys to leak. It can put a new image or new settings
# into the one service, and nothing else: not the network, the secrets or this
# role.
data "aws_iam_openid_connect_provider" "gitlab" {
  url = "https://gitlab.com"
}

resource "aws_iam_role" "ci" {
  name = "katana-ci-service"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRoleWithWebIdentity"
      Principal = { Federated = data.aws_iam_openid_connect_provider.gitlab.arn }
      Condition = {
        StringEquals = {
          "gitlab.com:aud" = "https://gitlab.com"
          "gitlab.com:sub" = "project_path:${var.gitlab_project}:ref_type:branch:ref:main"
        }
      }
    }]
  })
}

resource "aws_iam_role_policy" "ci" {
  name = "deploy-the-service"
  role = aws_iam_role.ci.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "TheService"
        Effect   = "Allow"
        Action   = ["ecs:CreateService", "ecs:UpdateService", "ecs:DescribeServices", "ecs:ListServiceDeployments", "ecs:TagResource"]
        Resource = "${local.ecs}:service/${aws_ecs_cluster.katana.name}/katana-server"
      },
      {
        Sid      = "ItsTaskDefinitions"
        Effect   = "Allow"
        Action   = ["ecs:RegisterTaskDefinition", "ecs:TagResource"]
        Resource = "${local.ecs}:task-definition/katana-server:*"
      },
      {
        # How Terraform learns that ECS went back to the last version.
        Sid      = "ItsDeployments"
        Effect   = "Allow"
        Action   = "ecs:DescribeServiceDeployments"
        Resource = "${local.ecs}:service-deployment/${aws_ecs_cluster.katana.name}/katana-server/*"
      },
      {
        # AWS takes no narrower resource for these.
        Sid      = "LookAndRetire"
        Effect   = "Allow"
        Action   = ["ecs:DescribeTaskDefinition", "ecs:DeregisterTaskDefinition", "ecs:DescribeClusters"]
        Resource = "*"
      },
      {
        Sid    = "ItsScaling"
        Effect = "Allow"
        Action = [
          "application-autoscaling:RegisterScalableTarget",
          "application-autoscaling:DescribeScalableTargets",
          "application-autoscaling:PutScalingPolicy",
          "application-autoscaling:DescribeScalingPolicies",
          "application-autoscaling:ListTagsForResource",
          "application-autoscaling:TagResource",
        ]
        Resource = "*"
      },
      {
        Sid       = "ScalingRoleOnFirstUse"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "*"
        Condition = { StringEquals = { "iam:AWSServiceName" = "ecs.application-autoscaling.amazonaws.com" } }
      },
      {
        Sid       = "ItsRoles"
        Effect    = "Allow"
        Action    = "iam:PassRole"
        Resource  = [aws_iam_role.execution.arn, aws_iam_role.task.arn]
        Condition = { StringEquals = { "iam:PassedToService" = "ecs-tasks.amazonaws.com" } }
      },
      {
        Sid      = "WhereItRuns"
        Effect   = "Allow"
        Action   = "ssm:GetParameter"
        Resource = "${local.arn}/service"
      },
      {
        Sid      = "ItsState"
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject"]
        Resource = "${local.state_bucket}/service.tfstate"
      },
      {
        Sid      = "ItsStateLock"
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject"]
        Resource = "${local.state_bucket}/service.tfstate.tflock"
      },
      {
        Sid       = "FindItsState"
        Effect    = "Allow"
        Action    = "s3:ListBucket"
        Resource  = local.state_bucket
        Condition = { StringLike = { "s3:prefix" = "service.tfstate*" } }
      },
    ]
  })
}

locals {
  ecs          = "arn:aws:ecs:${var.region}:${data.aws_caller_identity.current.account_id}"
  state_bucket = "arn:aws:s3:::katana-terraform-387219500825"
}
