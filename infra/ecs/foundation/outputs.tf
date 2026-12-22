output "certificate_cname" {
  description = "Add this CNAME at the DNS host; it must stay there for renewals."
  value = [for o in aws_acm_certificate.api.domain_validation_options : {
    name = o.resource_record_name, value = o.resource_record_value
  }]
}

output "load_balancer" {
  description = "Point the domain (CNAME) here."
  value       = aws_lb.katana.dns_name
}

output "ci_role" {
  description = "AWS_ROLE_ARN for the deploy job in .gitlab-ci.yml."
  value       = aws_iam_role.ci.arn
}
