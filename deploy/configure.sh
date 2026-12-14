#!/usr/bin/env bash
# Add or change API keys on the server, then restart and test everything.
#
#   cd ~/amplifly && ./deploy/configure.sh
#
# Keys are typed without showing on screen and only ever written to .env
# (mode 600). Press Enter on any question to keep the current value.
set -euo pipefail
cd "$(dirname "$0")/.."

ENV_FILE=.env
umask 077
[ -f "$ENV_FILE" ] || { echo "No .env here. Create it first (see deploy/terraform/README.md)."; exit 1; }
chmod 600 "$ENV_FILE"
cp "$ENV_FILE" .env.bak   # one backup of the previous version, also mode 600

get_env() { grep -m1 "^$1=" "$ENV_FILE" 2>/dev/null | cut -d= -f2- || true; }

set_env() { # KEY VALUE : replace or add, without echoing the value
  local key=$1 val=$2 tmp
  case "$val" in *$'\n'*) echo "  (ignored: value has a line break)"; return;; esac
  tmp=$(mktemp)
  grep -v "^${key}=" "$ENV_FILE" > "$tmp" || true
  printf '%s=%s\n' "$key" "$val" >> "$tmp"
  cat "$tmp" > "$ENV_FILE"
  rm -f "$tmp"
}

ask() { # KEY "Question" secret|plain
  local key=$1 question=$2 mode=${3:-secret} cur state val
  cur=$(get_env "$key")
  if [ -n "$cur" ] && [ "$cur" != "pending" ]; then
    if [ "$mode" = plain ]; then state="[$cur]"; else state="[set, Enter keeps it]"; fi
  else
    state="[not set]"
  fi
  if [ "$mode" = secret ]; then
    read -r -s -p "  $question $state: " val; echo
  else
    read -r -p "  $question $state: " val
  fi
  val=$(printf '%s' "$val" | tr -d '\r' | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')
  if [ -n "$val" ]; then set_env "$key" "$val"; echo "    saved $key"; fi
}

restart_app() {
  echo "Restarting the app with the new settings..."
  docker compose up -d --force-recreate app >/dev/null
  for _ in $(seq 1 30); do
    if docker compose exec -T app /server health >/dev/null 2>&1; then echo "  app is up"; return 0; fi
    sleep 2
  done
  echo "  app did not come up. Last log lines:"; docker compose logs app --tail 20; return 1
}

section_x() {
  echo; echo "X  (developer.x.com → your app → Keys and tokens)"
  ask X_CLIENT_ID     "OAuth 2.0 Client ID" plain
  ask X_CLIENT_SECRET "OAuth 2.0 Client Secret (Enter to skip for a public client)"
  ask X_BEARER_TOKEN  "Bearer Token (reads creator posts for campaign reports)"
  local base; base=$(get_env BASE_URL)
  set_env X_REDIRECT_URL "${base%/}/auth/x/callback"
}

section_ai() {
  echo; echo "AI writer  (console.x.ai → API keys)"
  ask XAI_API_KEY "xAI API key"
  ask GROK_MODEL  "Model name (the check below lists the ones your key can use)" plain
}

section_email() {
  echo; echo "Email  (resend.com → API Keys → Create, Full access)"
  ask RESEND_API_KEY "Resend API key"
  [ -n "$(get_env EMAIL_FROM)" ] || set_env EMAIL_FROM "Amplifly <reports@amplifly.app>"
}

section_dodo() {
  echo; echo "Payments  (Dodo → Developer → API keys)"
  local cur mode
  cur=$(get_env DODO_ENV); cur=${cur:-test_mode}
  read -r -p "  Mode: test or live? [$cur]: " mode
  case "$mode" in
    live|live_mode) set_env DODO_ENV live_mode ;;
    test|test_mode) set_env DODO_ENV test_mode ;;
    "") set_env DODO_ENV "$cur" ;;
    *) echo "    unknown mode, keeping $cur" ;;
  esac
  ask DODO_API_KEY "Dodo API key for $(get_env DODO_ENV)"
  [ -n "$(get_env DODO_API_KEY)" ] || { echo "    no key, skipping product setup"; return; }

  restart_app
  echo "  Creating or finding the plans, credit packs and the webhook in Dodo..."
  local out
  if ! out=$(docker compose exec -T app /server dodo-setup); then
    echo "  Dodo setup failed (see above). Fix it and run this script again."; return 1
  fi
  while IFS='=' read -r key val; do
    case "$key" in
      DODO_PRODUCT_*_MONTHLY|DODO_PRODUCT_*_YEARLY|DODO_PRODUCT_CREDITS*|DODO_WEBHOOK_SECRET) set_env "$key" "$val" ;;
    esac
  done <<< "$out"
  echo "    saved the product IDs and the webhook secret"
}

section_monid() {
  echo; echo "Creator search  (monid.ai → API keys → Create; top up the wallet with a few dollars)"
  ask MONID_API_KEY "Monid API key"
}

echo "Amplifly setup. Enter keeps what's there."
echo "  1) X   2) AI   3) Email   4) Payments   5) All   6) Just run the check   7) Creator search (Monid)"
read -r -p "Choose [5]: " pick
case "${pick:-5}" in
  1) section_x ;;
  2) section_ai ;;
  3) section_email ;;
  4) section_dodo ;;
  5) section_x; section_ai; section_email; section_dodo; section_monid ;;
  6) ;;
  7) section_monid ;;
  *) echo "Unknown choice"; exit 1 ;;
esac

chmod 600 "$ENV_FILE"
restart_app
echo; echo "Checking every setting and key against the real services..."
docker compose exec -T app /server check || true
