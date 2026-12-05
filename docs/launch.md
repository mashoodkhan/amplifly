# Launch: plug in the keys

The site is live at https://amplifly.app on AWS (see `deploy/terraform/README.md` for the server).
Everything is built. What's left is creating four accounts, pasting their keys in with one script,
and testing once.

Until the X keys are in, sign-in shows an "Opening soon" page that collects emails.
`server waitlist` lists them.

## 1. Get the keys

Do these in any order. Paste the keys **only into the setup script on the server**: never into chat,
GitHub or a document.

### X developer app (developer.x.com)
1. Sign up, create a **Project** and an **App** inside it.
2. App → **User authentication settings** → Set up:
   - App permissions: **Read**
   - Type of app: **Web App, Automated App or Bot** (confidential client)
   - Callback URL: `https://amplifly.app/auth/x/callback`
   - Website URL: `https://amplifly.app`. Terms: `https://amplifly.app/terms`. Privacy: `https://amplifly.app/privacy`
3. **Keys and tokens** → copy the **OAuth 2.0 Client ID** and **Client Secret**, and the **Bearer Token**.
4. **Billing**: buy credits (start with $10) and **set a spending limit**.

### xAI (console.x.ai)
1. Add $10 of credits and **set a spending limit**.
2. **API keys** → Create. You'll also be asked for a model name: the setup check prints the models
   your key can use, so you can paste the key first and pick the model after.

### Resend (resend.com)
1. Domain `amplifly.app` must show **Verified** (DNS records are already at Namecheap).
2. **API Keys** → Create, permission **Full access** (lets the check confirm the domain).

### Dodo Payments (dodopayments.com)
1. Finish sign-up and submit verification (KYC). Payouts need it; test mode works before.
2. **Developer → API keys** → create a **test mode** key first.
3. In Settings, turn **off** adaptive or local-currency pricing (prices are USD only).

You do **not** create products or the webhook by hand: the setup script does it.

### Support inbox
Namecheap → amplifly.app → **Email Forwarding** → forward `support@` to your Gmail.
Brand early-access signups and user emails go there.

## 2. Paste them in (on the server)

```bash
ssh amplifly
cd ~/amplifly && git pull && docker compose up -d --build
./deploy/configure.sh
```

Choose **5) All**. It asks for each key (typing is hidden), saves them to `.env`, creates the 8 Dodo
plans, the 3 credit packs and the webhook, restarts the app, then tests every key against the real service and tells you
exactly what's wrong if anything is. Run it again any time to change one key (choose 1–4), or
`6) Just run the check`.

The check also runs on its own: `docker compose exec app /server check`.

The free no-sign-in account checker (/check) is **off** by default, so X is only paid for people who sign in. To turn it on later: add `CHECKER_ENABLED=true` to `.env` and run `docker compose up -d` (each check costs about $0.11; `CHECKER_DAILY_LIMIT` caps the day).

## 3. Test (about 20 minutes)

- [ ] Sign in with @fromcodetocloud. The first report appears within a minute.
- [ ] **Compare the numbers with X's own analytics** (impressions, likes, profile clicks).
- [ ] Sign out, then sign in with your email. The link arrives, and after connecting X once, email sign-in works alone.
- [ ] Buy **Creator** with a Dodo test card (Dodo docs list them). The dashboard shows Creator within a minute.
- [ ] Cancel in the billing portal. The plan stays until the period end.
- [ ] On a free account, buy the **10 credits** pack with a test card. Campaign reports shows "10 credits left" within a minute. Make a 2-post report: it shows 8 left.
- [ ] Refund that payment in the Dodo dashboard. The remaining credits disappear.
- [ ] Run a weekly report and check its cost (should be under ~$1.10 on Creator):
      ```bash
      cd ~/amplifly && curl -s -X POST -H "X-Admin-Token: $(grep ^ADMIN_TOKEN .env | cut -d= -f2)" \
        "http://127.0.0.1:8080/admin/run?user=<your x id>&window=weekly"
      ```
      Your X id: `sudo ls /var/lib/docker/volumes/amplifly_appdata/_data/users` (file names are X ids).
- [ ] The report email arrives and isn't in spam.
- [ ] Campaign report: set your plan to Agency with the admin plan call, open **Campaign reports**, paste 2–3 recent creator posts with fees, and check the views match each post on X.
- [ ] White-label: on Agency, set a name, colour and logo, then open the campaign report in a private window (after turning on sharing). No Amplifly branding should show.
- [ ] Delete a second test account: it disappears from X → Settings → Connected apps.

## 4. Go live

```bash
./deploy/configure.sh   # choose 4) Payments, answer "live", paste the live API key
```
That switches to live mode and creates the live plans and webhook. Then check:

- [ ] `docker compose exec app /server check` says **Ready.**
- [ ] Spending limits are set in X, xAI and AWS (the AWS budget email was confirmed).
- [ ] Read `/privacy` and `/terms` once.

## Day to day

| Task | Where | Command |
|---|---|---|
| Ship new code | Mac | `./deploy/deploy.sh` |
| Change a key | server | `./deploy/configure.sh` |
| Test all keys | server | `docker compose exec app /server check` |
| Early-access list | server | `docker compose exec app /server waitlist` |
| Logs | server | `docker compose logs app --tail 100` |
| Stop / start the server | Mac | see `deploy/terraform/README.md` |
| Backups | AWS | daily snapshots, 7 kept (automatic) |
