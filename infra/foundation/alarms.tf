# What users would notice, from what AWS measures by itself.

resource "aws_sns_topic" "alarms" {
  name = "katana-alarms"
}

resource "aws_sns_topic_subscription" "email" {
  count     = var.alert_email == null ? 0 : 1
  topic_arn = aws_sns_topic.alarms.arn
  protocol  = "email"
  endpoint  = var.alert_email
}

locals {
  lb     = { LoadBalancer = aws_lb.katana.arn_suffix }
  target = { LoadBalancer = aws_lb.katana.arn_suffix, TargetGroup = aws_lb_target_group.server.arn_suffix }

  alarms = {
    replica-down = {
      about     = "A replica has failed its health check for 5 minutes."
      space     = "AWS/ApplicationELB", metric = "UnHealthyHostCount", dimensions = local.target
      statistic = "Maximum", over = 0, periods = 5
    }
    server-errors = {
      about     = "The server answered 5xx more than 5 times a minute."
      space     = "AWS/ApplicationELB", metric = "HTTPCode_Target_5XX_Count", dimensions = local.target
      statistic = "Sum", over = 5, periods = 3
    }
    lb-errors = {
      about     = "The load balancer had no replica to answer with, or one broke off, more than 5 times a minute."
      space     = "AWS/ApplicationELB", metric = "HTTPCode_ELB_5XX_Count", dimensions = local.lb
      statistic = "Sum", over = 5, periods = 3
    }
    slow = {
      about     = "p99 over 500 ms for 5 minutes, over all routes. Checks take 1 ms; the slowest routes wait for Neon."
      space     = "AWS/ApplicationELB", metric = "TargetResponseTime", dimensions = local.target
      statistic = "p99", over = 0.5, periods = 5
    }
    redis-full = {
      about      = "Redis is over 80% full. It drops rate limits next."
      space      = "AWS/ElastiCache", metric = "DatabaseMemoryUsagePercentage"
      dimensions = { CacheClusterId = "${aws_elasticache_replication_group.redis.replication_group_id}-001" }
      statistic  = "Maximum", over = 80, periods = 5
    }
  }
}

resource "aws_cloudwatch_metric_alarm" "alarm" {
  for_each          = local.alarms
  alarm_name        = "katana-${each.key}"
  alarm_description = each.value.about

  namespace   = each.value.space
  metric_name = each.value.metric
  dimensions  = each.value.dimensions
  # Percentiles go in another argument than the plain statistics.
  statistic          = startswith(each.value.statistic, "p") ? null : each.value.statistic
  extended_statistic = startswith(each.value.statistic, "p") ? each.value.statistic : null

  comparison_operator = "GreaterThanThreshold"
  threshold           = each.value.over
  period              = 60
  evaluation_periods  = each.value.periods
  treat_missing_data  = "notBreaching" # no errors, no data

  alarm_actions = [aws_sns_topic.alarms.arn]
  ok_actions    = [aws_sns_topic.alarms.arn]
}
