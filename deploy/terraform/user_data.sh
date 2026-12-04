#!/bin/bash
# First boot: Docker, Compose and git. The app itself is cloned and started by
# hand (the repo is private and the .env holds secrets; neither belongs here,
# because user data is readable from the instance metadata).
set -euo pipefail
export DEBIAN_FRONTEND=noninteractive
apt-get update -y
apt-get install -y docker.io docker-compose-v2 git unattended-upgrades
systemctl enable --now docker
usermod -aG docker ubuntu
# 1 GB swap so the Go build in docker never runs out of memory on 2 GB RAM
if [ ! -f /swapfile ]; then
  fallocate -l 1G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
  echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi
touch /var/lib/amplifly-ready
