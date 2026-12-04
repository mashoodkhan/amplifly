terraform {
  required_version = ">= 1.5"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

provider "aws" {
  region  = var.region
  profile = var.aws_profile

  # Refuse to touch any account except the one you name. Stops a work profile
  # or leftover AWS_* environment variables from deploying into the wrong place.
  allowed_account_ids = var.aws_account_id == "" ? null : [var.aws_account_id]

  default_tags {
    tags = {
      Project   = "amplifly"
      ManagedBy = "terraform"
    }
  }
}
