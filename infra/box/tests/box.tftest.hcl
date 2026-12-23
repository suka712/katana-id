# Runs without AWS: the provider is mocked, so this checks what the
# configuration asks for, not what AWS says to it.

mock_provider "aws" {
  mock_data "aws_iam_openid_connect_provider" {
    defaults = { arn = "arn:aws:iam::123456789012:oidc-provider/gitlab.com" }
  }
  mock_resource "aws_lightsail_instance" {
    defaults = { arn = "arn:aws:lightsail:ap-southeast-1:123456789012:Instance/1" }
  }
}

run "costs_five_dollars" {
  assert {
    condition     = aws_lightsail_instance.box.bundle_id == "nano_3_0" && length(aws_lightsail_instance.box.add_on) == 0
    error_message = "A bigger box or snapshots cost more. If that is meant, change the price in infra/README.md too."
  }
}

run "names_dont_clash" {
  assert {
    condition     = aws_lightsail_instance.box.name != aws_lightsail_static_ip.box.name
    error_message = "Lightsail refuses a server with the name of an address."
  }
}

run "only_ssh_and_the_web_get_in" {
  assert {
    condition     = toset([for p in aws_lightsail_instance_public_ports.box.port_info : "${p.protocol} ${p.from_port}-${p.to_port}"]) == toset(["tcp 22-22", "tcp 80-80", "tcp 443-443"])
    error_message = "Redis and the replicas are not for the internet."
  }
}

run "no_secret_is_in_the_setup" {
  assert {
    condition     = !strcontains(aws_lightsail_instance.box.user_data, "postgres://") && strcontains(aws_lightsail_instance.box.user_data, "openssl rand")
    error_message = "user_data is in Terraform's state and readable on the box."
  }
}

run "ci_can_only_reach_this_box_from_main" {
  assert {
    condition     = jsondecode(aws_iam_role.ci.assume_role_policy).Statement[0].Condition.StringEquals["gitlab.com:sub"] == "project_path:nauri/katana-id:ref_type:branch:ref:main"
    error_message = "Another branch or project could deploy."
  }
  assert {
    condition     = jsondecode(aws_iam_role_policy.ci.policy).Statement == [{ Effect = "Allow", Action = "lightsail:GetInstanceAccessDetails", Resource = "arn:aws:lightsail:ap-southeast-1:123456789012:Instance/1" }]
    error_message = "One action, one box."
  }
}
