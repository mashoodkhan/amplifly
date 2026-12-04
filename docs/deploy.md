# Deploy and launch checklist

Everything runs as one container plus a `/data` volume. Run a **single instance**: the Friday scheduler runs inside the app, and the file store isn't shared.

## 1. Server (Hetzner + Coolify, about €5/month)
1. Create a Hetzner Cloud server: Ubuntu 24.04, CX22 (2 vCPU / 4 GB) is plenty. Add your SSH key.
2. Install Coolify: `curl -fsSL https://cdn.coollabs.io/coolify/install.sh | bash`, then open `http://<server-ip>:8000`.
3. In Coolify: **New resource → Public/Private Git repo** (your GitHub repo), build pack **Dockerfile**, port **8080**.
4. **Persistent storage:** mount a volume at `/data`.
5. **Domain:** set `https://amplifly.app`. Coolify issues the HTTPS certificate.
6. **Health check:** path `/healthz`.
7. **Environment variables:** everything from `.env.example` (see below). Generate secrets with `openssl rand -hex 32`.

DNS (Namecheap → Domain List → amplifly.app → Advanced DNS): an `A` record with host `@` pointing at the server IP. Remove the default parking records. `.app` only works over HTTPS, which Coolify sets up automatically.

## 2. X developer app (developer.x.com)
- User authentication settings → OAuth 2.0 → type **Web App**.
- Callback URL: `https://amplifly.app/auth/x/callback` (keep `http://localhost:8080/auth/x/callback` for local testing).
- Website URL: `https://amplifly.app`. Terms: `/terms`. Privacy: `/privacy`.
- App permissions: **Read** only.
- Env: `X_CLIENT_ID`, `X_CLIENT_SECRET`, `X_REDIRECT_URL=https://amplifly.app/auth/x/callback`.
- Buy credits and **set a spending limit**.
- Optional: copy the app-only **Bearer Token** (Keys and tokens) → `X_BEARER_TOKEN` to turn on the free `/check` page.

## 3. xAI (console.x.ai)
- API key → `XAI_API_KEY`. Pick the model on docs.x.ai → `GROK_MODEL`.
- **Set a spending limit.** Keep `GROK_NICHE_SCAN=false` until you've checked the X Search request format (`internal/grok/grok.go → SearchX`).

## 4. Dodo Payments (test mode first)
1. Create 8 **subscription** products in test mode, all USD, tax-inclusive:
   Starter $7/mo + $70/yr · Creator $12/mo + $120/yr · Pro $24/mo + $240/yr · Agency $49/mo + $490/yr.
2. Turn **off** local-currency / adaptive pricing (margins assume these USD prices).
3. Developer → Webhooks → add `https://amplifly.app/webhooks/dodo` and subscribe to all `subscription.*` events. Copy the `whsec_...` secret.
4. Env: `DODO_ENV=test_mode`, `DODO_API_KEY`, `DODO_WEBHOOK_SECRET`, `DODO_PRODUCT_*` (8 product IDs: Starter, Creator, Pro and Agency, monthly and yearly).
5. Customer portal: set the return URL to `https://amplifly.app/app`.

## 5. Email (resend.com)
Verify `amplifly.app` (DNS records), then `RESEND_API_KEY` and `EMAIL_FROM="Amplifly <reports@amplifly.app>"`.

## 6. Test before going live
- [ ] Sign in with both your X accounts. The first report appears within a minute.
- [ ] **Compare every number with X's own analytics** (impressions, likes, profile clicks). Note any mismatch.
- [ ] Buy Creator with a Dodo test card. The plan changes to Creator on the dashboard within a minute.
- [ ] Cancel in the billing portal. The plan stays until the period end shown on the dashboard.
- [ ] Trigger a weekly report, on the server (admin is not public): `curl -X POST -H "X-Admin-Token: $ADMIN_TOKEN" "http://127.0.0.1:8080/admin/run?user=<id>&window=weekly"`. It prints the cost per report, which should be under ~$1.10 on Creator.
- [ ] Turn on sharing for a report and open the link in a private window.
- [ ] Delete a test account. The subscription is cancelled in Dodo and the account is gone from X Connected apps.
- [ ] Check the email arrives and isn't in spam.

## 7. Go live
- [ ] Fill in `LEGAL_NAME`, `SUPPORT_EMAIL` and `PRODUCT_NAME`, and read `/privacy` and `/terms` (have a lawyer review them if you can).
- [ ] Dodo: finish verification, recreate the 8 products in **live** mode, add the live webhook, switch to `DODO_ENV=live_mode` and live keys/IDs.
- [ ] Spending limits set in the X and xAI consoles.
- [ ] Backups: daily snapshot of the `/data` volume (Hetzner snapshots or `restic` to object storage).
- [ ] Uptime monitor on `https://amplifly.app/healthz` (UptimeRobot / Better Stack, free tier).

## Option B: any Linux server (AWS EC2, Hetzner, DigitalOcean) with Docker Compose

No Coolify needed. `docker-compose.yml` runs the app plus Caddy, which gets the HTTPS certificate for amplifly.app by itself.

1. Server: Ubuntu 24.04, 2 GB RAM (EC2 `t4g.small` or `t3.small`), ports 22, 80 and 443 open, an Elastic IP.
2. DNS: Namecheap → Advanced DNS → A record, host `@`, value = the server IP. Optional: CNAME `www` → `amplifly.app.`
3. On the server:
   ```bash
   sudo apt-get update && sudo apt-get install -y docker.io docker-compose-v2 git
   sudo usermod -aG docker $USER && newgrp docker
   git clone https://github.com/mashoodkhan/amplifly.git && cd amplifly   # private repo: use a GitHub token as the password
   cp .env.example .env && nano .env     # fill in the values (see below)
   docker compose up -d --build
   ```
4. Update later: `git pull && docker compose up -d --build`
5. Back up: `docker run --rm -v amplifly_appdata:/data -v $PWD:/b alpine tar czf /b/amplifly-data.tgz -C /data .`
6. Move to another server: copy that backup, restore it into the new server's volume, start, and point the A record at the new IP.
