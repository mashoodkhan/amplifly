# Amplifly: make your posts fly

Weekly X analytics for creators, brands and agencies.

A weekly X (Twitter) growth report. Every Friday each user gets their exact numbers, why their top posts worked, what to stop doing, a tone check for generic or AI-sounding posts and replies, and post ideas for next week.

**Accuracy rule:** every number comes from the X API and is computed in Go. Grok only explains the numbers, and a validator rejects any AI sentence that contains a number not found in the data. If Grok keeps inventing numbers, or isn't configured, a rule-based writer takes over, so a report always goes out.

## How it works

```
Friday, user's local send hour (scheduler wakes at :00 and :30)
  1. xapi       fetch Thu–Wed posts + replies with private metrics (one pull)
  2. stats      every number, ranking and comparison (pure Go, unit-tested)
  3. tone       generic / repeated / AI-phrase / hashtag / link checks (exact counts)
  4. insights   Grok writes the advice from FACTS -> validator -> retry or drop
  5. niche      optional Grok X Search scan, once per niche per week, cached
  6. report     HTML page with server-rendered SVG charts at /r/{id}
  7. email      "your report is ready" link via Resend
```

| Path | What it does |
|---|---|
| `internal/window` | Thursday–Wednesday windows; signup window (last 7 full days) |
| `internal/xapi` | OAuth 2.0 PKCE, timeline fetch, reply cap, billable-read counter |
| `internal/stats` | Summary, deltas, top/bottom posts, formats, best hours, reply targets |
| `internal/tone` | Tone and spam pattern checks (never claims a post *is* AI) |
| `internal/validate` | Number checker for AI text (handles 12.3k, 4,210, 3.1%, "up 32%", "2x") |
| `internal/insights` | Grok prompt + retries, rule-based fallback, niche scan |
| `internal/report` | Report model, HTML template, SVG charts |
| `internal/pipeline` | One report end to end, token refresh, per-user lock |
| `internal/scheduler` | Friday runs per timezone, Saturday/Sunday retries, 1h backoff |
| `internal/store` | File store (JSON). `migrations/001_init.sql` is the Postgres schema for later |
| `internal/web` | Landing, Sign in with X, dashboard, report pages, Agency invites, admin endpoints |

The code uses the standard library only: no dependencies, one static binary.

## Run locally

```bash
go run ./cmd/demo -out sample-report.html   # sample report, no keys needed
go test ./...                               # includes an end-to-end test with fake X + Grok servers

cp .env.example .env    # fill in values, then:
set -a; source .env; set +a
go run ./cmd/server     # http://localhost:8080 , sample at /sample
```

### X developer app setup
1. developer.x.com → your app → **User authentication settings** → OAuth 2.0, type **Web App** (confidential) or **Native App** (public).
2. Callback URL: `http://localhost:8080/auth/x/callback` (plus your production URL).
3. Scopes requested: `tweet.read users.read offline.access`.
4. Put the Client ID/Secret in `.env` and buy a few dollars of X API credits.

### Test without billing
Sign in once, then:
```bash
curl -X POST -H "X-Admin-Token: $ADMIN_TOKEN" "localhost:8080/admin/plan?user=<your x id>&plan=creator"
curl -X POST -H "X-Admin-Token: $ADMIN_TOKEN" "localhost:8080/admin/run?user=<your x id>&window=weekly"
# prints the report URL plus x_reads, x_cost_usd, insights source and lines dropped by the validator
```
Your x id is the file name in `data/users/`.

## Deploy
Production runs on one AWS server built with Terraform (`deploy/terraform/README.md`): Docker Compose with the app and Caddy (HTTPS). Run **one** instance: the scheduler runs in-process.

- Ship code: `./deploy/deploy.sh` (from your Mac)
- Add or change keys: `./deploy/configure.sh` (on the server)
- Test every key: `docker compose exec app /server check`
- Create Dodo plans and webhook: `docker compose exec app /server dodo-setup` (configure.sh runs it for you)

## Pricing
Plan limits live in `internal/plans`. Margins, worst cases and assumptions are in `docs/pricing.md`. Re-run `python3 tools/margin.py` before changing prices or caps.

## Known limits / verify before launch
- **X API pricing** ($0.005 per post read) is configurable via `X_POST_READ_USD`. Re-check developer.x.com.
- **Follows per post aren't available** from the X API. The report shows the weekly follower change instead.
- **Private metrics** (profile and link clicks) are only returned for recent posts with the user's token. Missing ones are flagged in the report, never shown as 0.
- **Grok model names and X Search request shape** change often. Set `GROK_MODEL` from docs.x.ai and check `grok.SearchX` against the current docs before turning on `GROK_NICHE_SCAN`.

## Billing (Dodo Payments)
`internal/billing` creates checkout sessions (user id in metadata), verifies webhooks (Standard Webhooks HMAC, 5 min replay window) and maps subscription status to plans. **Only verified webhooks change a plan.** Out-of-order events are ignored, cancelled plans keep access until the paid period ends, and failed payments (on hold) drop to Free. Users manage or cancel billing in Dodo's customer portal. Deleting an account cancels the subscription first, then revokes X access, then deletes all data.

## Site pages
`/brands` + `/app/campaigns` campaign reports (paste creators' post links → scorecard, verdicts, fair prices, comment reactions; `internal/campaign`), `/c/{id}` campaign report pages, Agency white-label branding. `/` landing + pricing, `/sample`, `/privacy`, `/terms` (drafts filled from `LEGAL_NAME`, `LEGAL_COUNTRY`, `SUPPORT_EMAIL`, `PRODUCT_NAME`), `/app` dashboard (reports, plan, billing, settings, delete account).

Launch checklist (what to sign up for and where to paste keys): **`docs/launch.md`**.

## Next up
1. Free "analyze any handle" public scan (Grok-only, cached 7 days, 1 per email)
2. PDF export (headless Chrome renders `/r/{id}`)
3. Pro extras: competitor tracking, Tuesday check (re-run `tools/margin.py` after)
4. Postgres store (schema in `migrations/`), needed before running more than one instance

## Features beyond the weekly report

- **Competitors (Pro):** add up to 3 handles in settings; each weekly report compares your week with theirs (public numbers) and shows their top post.
- **Tuesday check (Pro):** a short mid-week report on your posts so far vs last week's pace. Rule-based, no AI.
- **Download PDF:** every report has a print-ready layout (agencies can send it to clients).
- **Any AI provider:** set `LLM_BASE_URL`, `LLM_API_KEY`, `LLM_MODEL` to use any OpenAI-compatible API instead of xAI.
- **Free account checker:** `/check?u=handle` shows anyone's recent public numbers. Rate-limited and cached; needs `X_BEARER_TOKEN`.

## Plans

Starter $7, Creator $15, Pro $29, **Agency $99**, plus pay-per-post credit packs ($39 / $149 / $449) (up to 5 X accounts on one bill). Limits live in `internal/plans`; margins in `docs/pricing.md` (`python3 tools/margin.py`).

Agency flow: the owner copies an invite link from `/app` (valid 7 days) and sends it to a client. The client signs in with X through it, and the account is added under the owner (read-only). Added accounts follow the owner's plan, their reports are emailed to the owner, and the owner can remove them any time. Deleting the owner's account removes its client accounts too.
