#!/bin/bash
# First boot: hardening, Docker, Compose and git. The app itself is cloned and
# started by hand (the repo is private and the .env holds secrets; neither
# belongs here, because user data is readable from the instance metadata).
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive

apt-get update -y
apt-get -o Dpkg::Options::=--force-confold upgrade -y
apt-get install -y docker.io docker-compose-v2 git unattended-upgrades

# SSM agent ships with Canonical's AMIs; make sure it's there and running.
snap list amazon-ssm-agent >/dev/null 2>&1 || snap install amazon-ssm-agent --classic
systemctl enable --now snap.amazon-ssm-agent.amazon-ssm-agent.service

# Security updates install daily; reboot for kernel updates at 03:30 IST if needed.
cat > /etc/apt/apt.conf.d/52amplifly <<'EOF'
Unattended-Upgrade::Automatic-Reboot "true";
Unattended-Upgrade::Automatic-Reboot-Time "22:00";
Unattended-Upgrade::Remove-Unused-Dependencies "true";
EOF
cat > /etc/apt/apt.conf.d/20auto-upgrades <<'EOF'
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
EOF

# SSH: keys only, no root (port 22 is closed anyway; this covers break-glass).
cat > /etc/ssh/sshd_config.d/90-amplifly.conf <<'EOF'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
X11Forwarding no
EOF
systemctl reload ssh || true

# Docker: rotate logs so they can't fill the disk; keep containers up across daemon restarts.
mkdir -p /etc/docker
cat > /etc/docker/daemon.json <<'EOF'
{
  "log-driver": "local",
  "log-opts": { "max-size": "10m", "max-file": "3" },
  "live-restore": true
}
EOF
systemctl enable docker
systemctl restart docker
usermod -aG docker ubuntu

# 1 GB swap so the Go build never runs out of memory on 2 GB RAM.
if [ ! -f /swapfile ]; then
  fallocate -l 1G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
  echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

touch /var/lib/amplifly-ready
