# One Lightsail server for the whole API: $5 a month, with its address and 1 TB
# of traffic. compose.yaml is what runs on it; deploy.sh puts it there.

resource "aws_lightsail_instance" "box" {
  name              = "katana-box" # Lightsail wants every name unique, also against the address's
  availability_zone = "ap-southeast-1a"
  blueprint_id      = "ubuntu_24_04"
  bundle_id         = "nano_3_0" # 512 MB, 2 vCPUs that can't run flat out for long; see infra/README.md for more
  ip_address_type   = "ipv4"     # over IPv6, Docker would hide who is calling from the rate limits
  user_data         = file("${path.module}/setup.sh")
}

# Outlives the box, so DNS never has to change. Free while it is attached.
resource "aws_lightsail_static_ip" "box" {
  name = "katana"
}

resource "aws_lightsail_static_ip_attachment" "box" {
  static_ip_name = aws_lightsail_static_ip.box.name
  instance_name  = aws_lightsail_instance.box.name

  lifecycle {
    replace_triggered_by = [aws_lightsail_instance.box.id] # a new box has the old one's name
  }
}

# All that gets in. SSH takes keys only, and is open to all because GitLab's
# runners have no fixed address.
resource "aws_lightsail_instance_public_ports" "box" {
  instance_name = aws_lightsail_instance.box.name

  dynamic "port_info" {
    for_each = [22, 80, 443]
    content {
      protocol  = "tcp"
      from_port = port_info.value
      to_port   = port_info.value
      cidrs     = ["0.0.0.0/0"]
    }
  }

  lifecycle {
    replace_triggered_by = [aws_lightsail_instance.box.id]
  }
}

# GitLab CI, deploying from main. It gets in with GitLab's OIDC token, so there
# are no keys to leak, and may do one thing: ask for a way into this box. There
# it is root, as whoever decides what code runs always is in effect.
data "aws_iam_openid_connect_provider" "gitlab" {
  url = "https://gitlab.com"
}

resource "aws_iam_role" "ci" {
  name = "katana-ci-box"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRoleWithWebIdentity"
      Principal = { Federated = data.aws_iam_openid_connect_provider.gitlab.arn }
      Condition = {
        StringEquals = {
          "gitlab.com:aud" = "https://gitlab.com"
          "gitlab.com:sub" = "project_path:nauri/katana-id:ref_type:branch:ref:main"
        }
      }
    }]
  })
}

resource "aws_iam_role_policy" "ci" {
  name = "deploy-to-the-box"
  role = aws_iam_role.ci.id
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "lightsail:GetInstanceAccessDetails"
      Resource = aws_lightsail_instance.box.arn
    }]
  })
}

# Lets Prometheus read the metrics (ops/ksx). Made here, but neither it nor
# anything it could be worked out from is in the state. For a new one, raise the
# version, apply, then `deploy.sh --secrets`, a deploy and ops/ksx/install.sh.
ephemeral "random_password" "metrics" {
  length  = 48
  special = false
}

resource "aws_ssm_parameter" "metrics_token" {
  name             = "/katana/METRICS_TOKEN"
  type             = "SecureString"
  value_wo         = ephemeral.random_password.metrics.result
  value_wo_version = 1
}

# DNS is at PA Vietnam and changed by hand. Terraform only looks: every plan
# warns if the name doesn't lead here.
check "dns" {
  data "dns_a_record_set" "api" {
    host = "api.katanaid.com"
  }
  assert {
    condition     = data.dns_a_record_set.api.addrs == tolist([aws_lightsail_static_ip.box.ip_address])
    error_message = "api.katanaid.com needs one A record, ${aws_lightsail_static_ip.box.ip_address}. It has: ${join(", ", data.dns_a_record_set.api.addrs)}"
  }
}

output "address" {
  description = "Where api.katanaid.com has to point (an A record)"
  value       = aws_lightsail_static_ip.box.ip_address
}
