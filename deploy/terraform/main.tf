locals {
  # Graviton (t4g, m7g, ...) types need the arm64 image.
  arch = can(regex("^[a-z]+[0-9]+[a-z]*g[a-z]*\\.", var.instance_type)) ? "arm64" : "amd64"
}

data "aws_ami" "ubuntu" {
  most_recent = true
  owners      = ["099720109477"] # Canonical
  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-${local.arch}-server-*"]
  }
  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
}

data "aws_vpc" "default" {
  default = true
}

# ---------------------------------------------------------------------------
# Access: AWS Systems Manager instead of an open SSH port.
# The instance role lets the SSM agent register; you connect with your own
# (short-lived, MFA-backed) AWS credentials, and every session is in CloudTrail.
# ---------------------------------------------------------------------------

data "aws_iam_policy_document" "ec2_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "instance" {
  name               = "amplifly-instance"
  assume_role_policy = data.aws_iam_policy_document.ec2_assume.json
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.instance.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "instance" {
  name = "amplifly-instance"
  role = aws_iam_role.instance.name
}

# Still uploaded: SSH runs *through* SSM (no port 22 open), which gives you scp
# and normal ssh tooling. The private key never leaves your Mac.
resource "aws_key_pair" "amplifly" {
  key_name   = "amplifly"
  public_key = file(pathexpand(var.ssh_public_key_path))
}

# ---------------------------------------------------------------------------
# Network: only 80/443 in. Out: only 80/443 (apt, Docker Hub, X, xAI, Resend,
# Dodo, SSM). DNS and NTP go to the Amazon resolver, which security groups
# don't filter.
# ---------------------------------------------------------------------------

resource "aws_security_group" "amplifly" {
  name        = "amplifly-web"
  description = "Amplifly: HTTP/HTTPS in, HTTP/HTTPS out"
  vpc_id      = data.aws_vpc.default.id

  ingress {
    description = "HTTP (redirect to HTTPS and ACME challenge)"
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  ingress {
    description = "HTTPS"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }

  # Break-glass only: empty by default, so no SSH port is open.
  dynamic "ingress" {
    for_each = var.ssh_allowed_cidr == "" ? [] : [var.ssh_allowed_cidr]
    content {
      description = "SSH (break-glass)"
      from_port   = 22
      to_port     = 22
      protocol    = "tcp"
      cidr_blocks = [ingress.value]
    }
  }

  egress {
    description = "HTTPS out"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
  egress {
    description = "HTTP out (Ubuntu package mirrors)"
    from_port   = 80
    to_port     = 80
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "aws_instance" "amplifly" {
  ami                     = data.aws_ami.ubuntu.id
  instance_type           = var.instance_type
  key_name                = aws_key_pair.amplifly.key_name
  iam_instance_profile    = aws_iam_instance_profile.instance.name
  vpc_security_group_ids  = [aws_security_group.amplifly.id]
  user_data               = file("${path.module}/user_data.sh")
  disable_api_termination = var.termination_protection
  monitoring              = false # detailed monitoring costs extra; basic 5-min metrics are free

  root_block_device {
    volume_size = var.root_volume_gb
    volume_type = "gp3"
    encrypted   = true
    tags = {
      Name     = "amplifly"
      Snapshot = "amplifly-daily" # picked up by the DLM policy below
    }
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required" # IMDSv2 only
    http_put_response_hop_limit = 1          # containers can't reach instance credentials
    instance_metadata_tags      = "disabled"
  }

  # t-family defaults to "unlimited", which bills extra for sustained CPU.
  # "standard" throttles instead, so the bill can't jump.
  credit_specification {
    cpu_credits = "standard"
  }

  tags = { Name = "amplifly" }

  lifecycle {
    ignore_changes = [ami] # a newer Ubuntu image must not replace the server (and its data)
  }
}

# Start or stop the server: terraform apply -var server_running=false
resource "aws_ec2_instance_state" "amplifly" {
  instance_id = aws_instance.amplifly.id
  state       = var.server_running ? "running" : "stopped"
}

resource "aws_eip" "amplifly" {
  instance = aws_instance.amplifly.id
  domain   = "vpc"
  tags     = { Name = "amplifly" }
}

# ---------------------------------------------------------------------------
# Backups: daily EBS snapshots, 7 kept. Incremental, so ~$1/month at most.
# ---------------------------------------------------------------------------

data "aws_iam_policy_document" "dlm_assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["dlm.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "dlm" {
  name               = "amplifly-dlm"
  assume_role_policy = data.aws_iam_policy_document.dlm_assume.json
}

resource "aws_iam_role_policy_attachment" "dlm" {
  role       = aws_iam_role.dlm.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSDataLifecycleManagerServiceRole"
}

resource "aws_dlm_lifecycle_policy" "daily" {
  description        = "amplifly daily snapshots"
  execution_role_arn = aws_iam_role.dlm.arn
  state              = "ENABLED"

  policy_details {
    resource_types = ["VOLUME"]
    target_tags    = { Snapshot = "amplifly-daily" }

    schedule {
      name      = "daily-7"
      copy_tags = true
      create_rule {
        interval      = 24
        interval_unit = "HOURS"
        times         = ["21:30"] # UTC = 03:00 IST
      }
      retain_rule {
        count = var.snapshot_retain_days
      }
    }
  }
}

# ---------------------------------------------------------------------------
# Cost alerts.
# ---------------------------------------------------------------------------

resource "aws_budgets_budget" "monthly" {
  count        = var.budget_alert_email == "" ? 0 : 1
  name         = "amplifly-monthly"
  budget_type  = "COST"
  limit_amount = var.monthly_budget_usd
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 80
    threshold_type             = "PERCENTAGE"
    notification_type          = "FORECASTED"
    subscriber_email_addresses = [var.budget_alert_email]
  }

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 100
    threshold_type             = "PERCENTAGE"
    notification_type          = "ACTUAL"
    subscriber_email_addresses = [var.budget_alert_email]
  }
}
