# Runs without AWS: the provider is mocked, so this checks what the
# configuration asks for, not what AWS says to it.

mock_provider "aws" {
  mock_data "aws_iam_openid_connect_provider" {
    defaults = { arn = "arn:aws:iam::123456789012:oidc-provider/gitlab.com" }
  }
  mock_resource "aws_lightsail_instance" {
    defaults = { arn = "arn:aws:lightsail:ap-southeast-1:123456789012:Instance/1" }
  }
  mock_resource "aws_lightsail_static_ip" {
    defaults = { ip_address = "192.0.2.1" }
  }
}

mock_provider "dns" {
  mock_data "dns_a_record_set" {
    defaults = { addrs = ["192.0.2.1"] }
  }
}

# What is imported can't come from a mocked provider.
override_resource { target = aws_s3_bucket.state }
override_resource { target = aws_s3_bucket_versioning.state }
override_resource { target = aws_s3_bucket_public_access_block.state }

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

run "metrics_token_stays_out_of_the_state" {
  assert {
    condition     = aws_ssm_parameter.metrics_token.type == "SecureString" && aws_ssm_parameter.metrics_token.value_wo == null && aws_ssm_parameter.metrics_token.value_wo_version == 1
    error_message = "Only value_wo is kept out of the state."
  }
}

run "nobody_else_reads_the_state" {
  assert {
    condition = alltrue([
      aws_s3_bucket_public_access_block.state.block_public_acls, aws_s3_bucket_public_access_block.state.block_public_policy,
      aws_s3_bucket_public_access_block.state.ignore_public_acls, aws_s3_bucket_public_access_block.state.restrict_public_buckets,
    ]) && aws_s3_bucket_versioning.state.versioning_configuration[0].status == "Enabled"
    error_message = "The state has to stay private, with old versions to go back to."
  }
}
