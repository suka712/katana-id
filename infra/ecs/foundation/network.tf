# Two zones. The load balancer and the tasks are in public subnets: tasks need a
# way out to Neon, Resend and the image registry, and a public address each
# costs a tenth of a NAT gateway. Nothing can reach them from outside: their
# security group only lets the load balancer in. Redis has no way out at all.

data "aws_availability_zones" "available" {
  state = "available"
}

locals {
  zones = slice(data.aws_availability_zones.available.names, 0, 2)
}

resource "aws_vpc" "katana" {
  cidr_block           = "10.20.0.0/16"
  enable_dns_hostnames = true
  tags                 = { Name = "katana" }
}

# The VPC comes with a security group that lets its members talk to each
# other. Nothing uses it; this empties it.
resource "aws_default_security_group" "unused" {
  vpc_id = aws_vpc.katana.id
}

resource "aws_internet_gateway" "katana" {
  vpc_id = aws_vpc.katana.id
}

resource "aws_subnet" "public" {
  count             = length(local.zones)
  vpc_id            = aws_vpc.katana.id
  availability_zone = local.zones[count.index]
  cidr_block        = cidrsubnet(aws_vpc.katana.cidr_block, 8, count.index)
  tags              = { Name = "katana-public-${count.index}" }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.katana.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.katana.id
  }
}

resource "aws_route_table_association" "public" {
  count          = length(local.zones)
  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.public.id
}

resource "aws_subnet" "private" {
  count             = length(local.zones)
  vpc_id            = aws_vpc.katana.id
  availability_zone = local.zones[count.index]
  cidr_block        = cidrsubnet(aws_vpc.katana.cidr_block, 8, 10 + count.index)
  tags              = { Name = "katana-private-${count.index}" }
}

# Who may talk to whom: anyone to the load balancer, the load balancer to the
# server, the server to Redis.

resource "aws_security_group" "lb" {
  name        = "katana-lb"
  description = "The load balancer"
  vpc_id      = aws_vpc.katana.id
}

resource "aws_security_group" "server" {
  name        = "katana-server"
  description = "The API server"
  vpc_id      = aws_vpc.katana.id
}

resource "aws_security_group" "redis" {
  name        = "katana-redis"
  description = "Redis"
  vpc_id      = aws_vpc.katana.id
}

resource "aws_vpc_security_group_ingress_rule" "lb" {
  for_each          = toset(["80", "443"])
  security_group_id = aws_security_group.lb.id
  description       = "Everyone; port 80 only redirects"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = tonumber(each.key)
  to_port           = tonumber(each.key)
}

resource "aws_vpc_security_group_egress_rule" "lb_to_server" {
  security_group_id            = aws_security_group.lb.id
  description                  = "The server"
  referenced_security_group_id = aws_security_group.server.id
  ip_protocol                  = "tcp"
  from_port                    = local.port
  to_port                      = local.port
}

resource "aws_vpc_security_group_ingress_rule" "server_from_lb" {
  security_group_id            = aws_security_group.server.id
  description                  = "The load balancer"
  referenced_security_group_id = aws_security_group.lb.id
  ip_protocol                  = "tcp"
  from_port                    = local.port
  to_port                      = local.port
}

resource "aws_vpc_security_group_egress_rule" "server_out" {
  for_each          = { https = 443, postgres = 5432 }
  security_group_id = aws_security_group.server.id
  description       = "AWS, Resend, the image registry (https); Neon (postgres)"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = each.value
  to_port           = each.value
}

resource "aws_vpc_security_group_egress_rule" "server_to_redis" {
  security_group_id            = aws_security_group.server.id
  description                  = "Redis"
  referenced_security_group_id = aws_security_group.redis.id
  ip_protocol                  = "tcp"
  from_port                    = 6379
  to_port                      = 6379
}

resource "aws_vpc_security_group_ingress_rule" "redis_from_server" {
  security_group_id            = aws_security_group.redis.id
  description                  = "The server"
  referenced_security_group_id = aws_security_group.server.id
  ip_protocol                  = "tcp"
  from_port                    = 6379
  to_port                      = 6379
}
