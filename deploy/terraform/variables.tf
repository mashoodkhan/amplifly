variable "region" {
  description = "AWS region. ap-south-1 (Mumbai) is closest to you; us-east-1 is closest to US users."
  type        = string
  default     = "ap-south-1"
}

variable "instance_type" {
  description = "t3.small = 2 vCPU, 2 GB RAM (~$15/month on demand). Enough for the first few hundred users."
  type        = string
  default     = "t3.small"
}

variable "root_volume_gb" {
  type    = number
  default = 20
}

variable "ssh_public_key_path" {
  description = "Path to your SSH public key, e.g. ~/.ssh/id_ed25519.pub"
  type        = string
}

variable "ssh_allowed_cidr" {
  description = "Who may SSH in. Use your own IP as x.x.x.x/32 (curl ifconfig.me). 0.0.0.0/0 allows anyone to try."
  type        = string
}

variable "budget_alert_email" {
  description = "Email for a monthly cost alert. Leave empty to skip the budget."
  type        = string
  default     = ""
}

variable "monthly_budget_usd" {
  type    = string
  default = "25"
}
