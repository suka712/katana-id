terraform {
  required_version = ">= 1.11" # write-only arguments

  required_providers {
    aws    = { source = "hashicorp/aws", version = "~> 6.75" }
    random = { source = "hashicorp/random", version = "~> 3.9" }
  }

  backend "s3" {
    bucket       = "katana-terraform-387219500825"
    key          = "foundation.tfstate"
    region       = "ap-southeast-1"
    encrypt      = true
    use_lockfile = true
  }
}

provider "aws" {
  region = var.region

  default_tags {
    tags = { project = "katana", managed_by = "terraform" }
  }
}
