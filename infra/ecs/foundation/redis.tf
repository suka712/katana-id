# Rate limits and recent revocations. One node, no snapshots, on purpose: when
# it is gone each replica counts alone and reads revocations from Postgres, and
# nothing in it is the only copy (ops/README.md, tested by
# scripts/test-scale.sh). Valkey is the open-source Redis, a fifth cheaper here.

resource "aws_elasticache_subnet_group" "redis" {
  name       = "katana"
  subnet_ids = aws_subnet.private[*].id
}

resource "aws_elasticache_parameter_group" "redis" {
  name   = "katana-valkey8"
  family = "valkey8"

  # If memory runs out, rate limits go first: the revocation stream has no
  # expiry, so it is never evicted.
  parameter {
    name  = "maxmemory-policy"
    value = "volatile-ttl"
  }
}

resource "aws_elasticache_replication_group" "redis" {
  replication_group_id = "katana"
  description          = "Rate limits and recent revocations"
  engine               = "valkey"
  engine_version       = "8.1"
  node_type            = var.redis_node_type
  num_cache_clusters   = 1
  parameter_group_name = aws_elasticache_parameter_group.redis.name
  subnet_group_name    = aws_elasticache_subnet_group.redis.name
  security_group_ids   = [aws_security_group.redis.id]

  transit_encryption_enabled = true
  at_rest_encryption_enabled = true
  auth_token_wo              = ephemeral.aws_ssm_parameter.redis_password.value
  auth_token_wo_version      = aws_ssm_parameter.redis_password.value_wo_version
  auth_token_update_strategy = "ROTATE" # the old one works too until the next change

  automatic_failover_enabled = false
  snapshot_retention_limit   = 0
  apply_immediately          = true
}
