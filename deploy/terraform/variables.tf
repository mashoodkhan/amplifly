variable "aws_profile" {
  description = "Named profile in ~/.aws/credentials (aws configure --profile amplifly)."
  type        = string
  default     = "amplifly"
}

variable "aws_account_id" {
  description = "Your personal 12-digit AWS account ID. Terraform refuses to run against any other account."
  type        = string

  validation {
    condition     = can(regex("^[0-9]{12}$", var.aws_account_id))
    error_message = "aws_account_id must be 12 digits (aws sts get-caller-identity --profile amplifly)."
  }
}

variable "region" {
  description = "AWS region. us-east-1 (N. Virginia): close to US users, ~80 ms to Europe, next to the X and xAI APIs."
  type        = string
  default     = "us-east-1"
}

variable "instance_type" {
  description = "t4g.small = 2 vCPU, 2 GB RAM, ARM (Graviton), $0.0168/h in us-east-1, cheaper than t3.small. Use t3.small for x86."
  type        = string
  default     = "t4g.small"
}

variable "termination_protection" {
  description = "Blocks accidental deletion of the server. Set false and apply before terraform destroy."
  type        = bool
  default     = true
}

variable "snapshot_retain_days" {
  description = "Daily EBS snapshots to keep."
  type        = number
  default     = 7
}

variable "root_volume_gb" {
  type    = number
  default = 20

  validation {
    condition     = var.root_volume_gb >= 8 && var.root_volume_gb <= 100
    error_message = "root_volume_gb must be between 8 and 100."
  }
}

variable "ssh_public_key_path" {
  description = "Path to your SSH PUBLIC key (ends in .pub), e.g. ~/.ssh/id_ed25519.pub"
  type        = string

  validation {
    condition     = endswith(var.ssh_public_key_path, ".pub") && fileexists(pathexpand(var.ssh_public_key_path))
    error_message = "ssh_public_key_path must point to an existing .pub file. Never use the private key here."
  }
}

variable "ssh_allowed_cidr" {
  description = "Break-glass only. Empty (default) = port 22 closed; you connect through SSM. To open temporarily: your IPv4 as x.x.x.x/32."
  type        = string
  default     = ""

  validation {
    # cidrnetmask only accepts IPv4, so this also rejects IPv6. 0.0.0.0/0 is refused outright.
    condition     = var.ssh_allowed_cidr == "" || (can(cidrnetmask(var.ssh_allowed_cidr)) && endswith(var.ssh_allowed_cidr, "/32"))
    error_message = "ssh_allowed_cidr must be empty or a single IPv4 like 49.37.10.20/32 (curl -4 ifconfig.me)."
  }
}

variable "budget_alert_email" {
  description = "Email for monthly cost alerts. Leave empty to skip the budget."
  type        = string
  default     = ""
}

variable "monthly_budget_usd" {
  type    = string
  default = "25"
}
