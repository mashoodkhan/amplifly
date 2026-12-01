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
| Creator | $5.72 | $12 | 36% |
| Pro | $11.99 | $24 | 34% |
| Agency (5 accounts maxed out) | $22.08 | $49 | 41% |

USD only. Keep Dodo's local-currency pricing off (or check margins first) so nobody pays a converted price below these.
A typical Creator user (about 15 posts and 60 replies a week) costs about $2.14/month.

Annual plans ($70 / $120 / $240 / $490 per year) stay profitable at worst case (64% / 26% / 22% / 30%).

## Agency
One subscription, up to 5 X accounts (the owner's + 4 clients). The owner shares an invite link from the dashboard
(valid 7 days); the client signs in with X through it and the account is added. Added accounts have no billing of
their own: they follow the owner's plan, and if the owner leaves Agency their reports pause. Reports are emailed
to the owner.

## Other guards
- Free signup report: worst case ~$0.37. Capped at `MAX_FREE_REPORTS_PER_DAY` (default 50, about $19/day max), and no free report for X accounts younger than `MIN_ACCOUNT_AGE_DAYS` (default 30).
- Niche scan: Creator/Pro only, once per niche per week, cached and shared.
- Set **spending limits in the X developer console and the xAI console** as a final backstop.
- Competitor tracking and the Tuesday check (Pro) are budgeted at ~$0.75/week but **not built yet**. Re-run the margin check when they are.
