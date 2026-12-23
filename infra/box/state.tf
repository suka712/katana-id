# Where this configuration keeps its state. Someone has to make the bucket before
# there is any (infra/README.md); from then on it is looked after here.
locals { state_bucket = "katana-terraform-387219500825" }

import {
  to = aws_s3_bucket.state
  id = local.state_bucket
}
resource "aws_s3_bucket" "state" {
  bucket = local.state_bucket
  lifecycle { prevent_destroy = true }
}

import {
  to = aws_s3_bucket_versioning.state
  id = local.state_bucket
}
resource "aws_s3_bucket_versioning" "state" {
  bucket = aws_s3_bucket.state.id
  versioning_configuration { status = "Enabled" }
}

import {
  to = aws_s3_bucket_public_access_block.state
  id = local.state_bucket
}
resource "aws_s3_bucket_public_access_block" "state" {
  bucket                  = aws_s3_bucket.state.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# Old versions are for undoing a mistake, and nobody notices one after 90 days.
resource "aws_s3_bucket_lifecycle_configuration" "state" {
  bucket = aws_s3_bucket.state.id
  rule {
    id     = "old-versions"
    status = "Enabled"
    filter {}
    noncurrent_version_expiration { noncurrent_days = 90 }
  }
  depends_on = [aws_s3_bucket_versioning.state]
}
