terraform {
  required_version = ">= 1.11"

  required_providers {
    aws    = { source = "hashicorp/aws", version = "~> 6.75" }
    dns    = { source = "hashicorp/dns", version = "~> 3.4" }
    random = { source = "hashicorp/random", version = "~> 3.7" }
  }

  backend "s3" {
    bucket       = "katana-terraform-387219500825"
    key          = "box.tfstate"
    region       = "ap-southeast-1"
    encrypt      = true
    use_lockfile = true
  }
}

provider "aws" {
  region = "ap-southeast-1"

  default_tags {
    tags = { project = "katana", managed_by = "terraform" }
  }
}
