#!/usr/bin/env bash
# Ship the latest code on GitHub to the server. Run on your Mac:
#
#   ./deploy/deploy.sh
#
# Needs: `ssh amplifly` working (see deploy/terraform/README.md) and an
# AWS session (`aws login --profile amplifly-login`).
set -euo pipefail
HOST=${AMPLIFLY_HOST:-amplifly}
SITE=${AMPLIFLY_URL:-https://amplifly.app}

echo "Deploying to $HOST..."
ssh "$HOST" 'set -e
  cd ~/amplifly
  git pull --ff-only
  docker compose up -d --build
  docker image prune -f >/dev/null
  docker compose ps'

echo "Waiting for $SITE..."
for _ in $(seq 1 45); do
  if curl -fsS -o /dev/null --max-time 5 "$SITE/healthz"; then
    echo "✓ $SITE is up"
    exit 0
  fi
  sleep 2
done
echo "✗ $SITE is not answering. Logs: ssh $HOST 'cd ~/amplifly && docker compose logs app --tail 50'"
exit 1
