# Pricing (current)

Creators pay a fixed price; agencies pay per use with credits. Worst case = every limit maxed, 20% VAT inside the price, international card fees (Dodo 4% + 1.5% + 0.5% subscriptions + 40c).

| Plan | Price | Includes | Worst-case cost | Worst-case margin (monthly / yearly) |
|---|---|---|---|---|
| Starter | $7/mo, $70/yr | Weekly report, what worked, what to avoid | $1.60 | 68% / 64% |
| Creator | $15/mo, $150/yr | + 14 ready-to-post posts a week (2 a day) | $5.98 | 47% / 38% |
| Agency | Pay as you go | Credits, see below | per action | 69%+ |

Credit packs (one-time, valid 12 months): 5 for $19, 10 for $39, 50 for $149, 200 for $449. Cheapest net per credit: $1.75 (200-pack).

| Action | Credits | Worst-case X + AI cost | Margin at $1.75/credit |
|---|---|---|---|
| Weekly report for one account, incl. 14 ready posts | 2 | $1.08 | 69% |
| Launch report, up to 100 quotes | 3 | $1.56 | 70% |
| Each extra 25 quotes | 1 | $0.38 | 79% |
| Campaign report, per creator post | 1 | $0.32 | 82% |

Rule: no action may cost more than $0.55 per credit in X + AI. Failed reports give credits back; launch reports give back credits for quotes not read. Agency weekly reports pause (no X calls) when credits run out, and the agency is emailed.

Free first report: no AI, at most ~$0.30 of X reads, one per X account ever, 10 a day max.

---

Older notes below are kept for history.

# Pricing and margins

Goal: **no plan can lose money, even for a user who maxes out every limit.**
Re-check with `python3 tools/margin.py` whenever X API, xAI or Dodo prices change.

## Assumptions (worst case)
- X API: $0.005 per post read, $0.010 per user read. Every analysed post is a billable read.
- Grok: up to 3 calls per report (validator retries), ~15k tokens each, output capped at 2,000 tokens → ≤ $0.06/report.
- 4.33 reports per month.
- Dodo, international card: 4% + 40¢ + 1.5% international + 0.5% subscription. Prices tax-inclusive at 20% VAT.
- USD pricing only (no India-specific pricing).

## Hard limits per report (enforced in code: `internal/plans`)
| Plan | Original posts | Replies | Max billable reads | Weekly | Niche trends |
|---|---|---|---|---|---|
| Free | 30 | 30 | 70 | first report only | no |
| Starter | 30 | 30 | 70 | yes | no |
| Creator | 50 | 150 | 210 | yes | yes |
| Pro | 80 | 300 | 390 | yes | yes |
| Agency (per account, up to 5) | 40 | 100 | 150 | yes | yes |

## Result
| Plan | Worst cost/mo | Price | Worst margin |
|---|---|---|---|
| Starter | $1.60 | $7 | 68% |
| Creator | $5.72 | $15 | 49% |
| Pro (incl. 5 campaign posts) | $13.59 | $29 | 38% |
| Agency (5 accounts + 20 campaign posts maxed out) | $28.48 | $99 | 63% |

USD only. Keep Dodo's local-currency pricing off (or check margins first) so nobody pays a converted price below these.
A typical Creator user (about 15 posts and 60 replies a week) costs about $2.14/month.

Annual plans ($70 / $150 / $290 / $990 per year) stay profitable at worst case (64% / 41% / 27% / 55%).

## Agency
One subscription, up to 5 X accounts (the owner's + 4 clients). The owner shares an invite link from the dashboard
(valid 7 days); the client signs in with X through it and the account is added. Added accounts have no billing of
their own: they follow the owner's plan, and if the owner leaves Agency their reports pause. Reports are emailed
to the owner.

## Pro extras (built)
- Competitors: up to 3 accounts, 30 original posts each per report → ≤ 3 user reads + 90 post reads ≈ $0.48/week.
- Tuesday check: original posts only, ≤ 50 post reads + 1 user read ≈ $0.26/week. No AI.
Both are inside the Pro worst case above.

## Campaign reports (built)
Paste creators' post links (up to 20 per report) and get views vs each creator's usual reach, engagement, cost per 1,000 views, a book-again verdict, a fair price, and what people said in replies and quotes.

Worst case per post: 1 lookup + 25 replies + 15 quotes + 15 earlier posts for the creator's usual reach = **56 post reads = $0.28**, plus one user read per creator. Comment labelling is one Grok call per 60 comments (a few cents per campaign).

| Plan | Campaign posts / month | Worst-case cost | Worst-case margin |
|---|---|---|---|
| Pro | 5 | $1.40 | 26% (was 34%) |
| Agency | 20 | $5.60 | 26% (was 41%) |

Failed reports don't count toward the monthly allowance. Replies are only read for posts under 7 days old (X's recent search), so older posts cost less.

## Credit packs: pay per post (built)
Campaign reports on any plan, Free included, without a subscription. **1 credit = 1 creator post.** Bought once through Dodo (one-time products, created by the Dodo setup).

| Pack | Price | Per post | Worst-case cost | Worst-case margin |
|---|---|---|---|---|
| 10 credits | $39 | $3.90 | $3.20 | 89% |
| 50 credits | $149 | $2.98 | $16.00 | 86% |
| 200 credits | $449 | $2.25 | $64.00 | 82% |

Worst case per credit: 56 post reads + 1 user read + comment labelling ≈ $0.32. Net revenue assumes 20% tax-inclusive and 4% + 1.5% + 40¢ fees.

Rules (enforced in `internal/credits` and `internal/web/campaigns.go`):
- A plan's monthly campaign posts are used first; credits pay only for posts beyond them.
- Credits last 12 months from purchase. The soonest-expiring are spent first.
- A report that fails, or never finishes and is deleted, gives its credits back.
- `payment.succeeded` adds credits once per payment (retries are ignored). `refund.succeeded` removes what's left of that payment's credits.
- Credits are stored apart from the user record (`data/credits/`), so nothing else can overwrite a purchase. Deleting the account deletes them.
- Agency client accounts can't buy credits; the agency account does.

The weekly report is never charged in credits.

## White-label (Agency)
Agency customers set a name, colour and PNG/JPG logo (200 KB max, checked by content, stored as a data URL). It replaces Amplifly branding on campaign reports and on their client accounts' weekly and Tuesday reports, including shared links and PDFs. It stops when the plan ends.

## Free account checker (`/check`)
Each fresh check reads 1 profile + up to 20 posts ≈ $0.11. Results are cached for 24h per handle (repeat checks are free),
and fresh checks are capped at `CHECKER_PER_IP` per visitor (default 3) and `CHECKER_DAILY_LIMIT` per day (default 30,
so at most ~$3.30/day). It only runs when `X_BEARER_TOKEN` is set.

## Other guards
- Free signup report: worst case ~$0.37. Capped at `MAX_FREE_REPORTS_PER_DAY` (default 50, about $19/day max), and no free report for X accounts younger than `MIN_ACCOUNT_AGE_DAYS` (default 30).
- Niche scan: Creator/Pro only, once per niche per week, cached and shared.
- Set **spending limits in the X developer console and the xAI console** as a final backstop.
