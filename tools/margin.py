# Re-run whenever X API, xAI, Dodo fees, caps or prices change: python3 tools/margin.py
# Worst-case monthly cost vs worst-case net revenue per plan.
X_POST=0.005; X_USER=0.010
GROK_PER_REPORT=0.06      # up to 3 Grok calls (validator retries), ~15k tokens each, flagship pricing
WEEKS=4.33
INR_PER_USD=88            # assumption, recheck
def x_cost(orig, rep): return (orig+rep)*X_POST + X_USER
plans = {
 # name: (orig cap, reply cap, extras per week)
 "Starter": (30, 30, 0.0),
 "Creator": (50, 150, 0.25),                     # niche scan: capped at 50 posts/week, worst case 1 user per niche
 "Pro":     (80, 300, 0.45+0.03 + 50*X_POST+X_USER+GROK_PER_REPORT),  # 3 competitors x30 posts + Tuesday check (50 posts)
}
AGENCY_ACCOUNTS=5
AGENCY=(40, 100, 0.25)   # per account, niche scan worst case
def net_usd(price, tax=0.20):    # intl card, tax-inclusive worst case (20% VAT)
    return price/(1+tax) - (price*0.06 + 0.40)  # 4% + 1.5% intl + 0.5% subs, +40c
def net_inr(price, gst=0.18):    # India UPI/cards, GST-inclusive
    return (price/(1+gst) - (price*0.045 + 13)) / INR_PER_USD
usd = {"Starter":7, "Creator":15, "Pro":29}
CREDIT_COST = 56*X_POST + X_USER + 0.03   # one campaign post, worst case
CAMPAIGN = {"Starter":0, "Creator":0, "Pro":5*CREDIT_COST}  # monthly campaign posts
inr_old = {"Starter":249, "Creator":449, "Pro":999}
inr_new = {"Starter":299, "Creator":999, "Pro":1999}
print(f"{'plan':8} {'worst cost/mo':>13} | {'USD net':>8} {'margin':>7} | {'INR old net':>11} {'margin':>7} | {'INR new net':>11} {'margin':>7}")
for p,(o,r,extra) in plans.items():
    c = (x_cost(o,r)+GROK_PER_REPORT+extra)*WEEKS + CAMPAIGN[p]
    u=net_usd(usd[p]); a=net_inr(inr_old[p]); b=net_inr(inr_new[p])
    print(f"{p:8} ${c:12.2f} | ${u:7.2f} {(u-c)/u*100:6.0f}% | ${a:10.2f} {(a-c)/a*100:6.0f}% | ${b:10.2f} {(b-c)/b*100:6.0f}%")
free = x_cost(30,30)+GROK_PER_REPORT
print(f"\nFree signup report worst case: ${free:.2f} each")
c1=(x_cost(*AGENCY[:2])+GROK_PER_REPORT+AGENCY[2])*WEEKS
ca=c1*AGENCY_ACCOUNTS + 20*CREDIT_COST   # + 20 campaign posts
for label,price,div in [("monthly $99",99,1),("annual $990",990,12)]:
    n=net_usd(price)/div
    print(f"Agency {label}: {AGENCY_ACCOUNTS} accounts x ${c1:.2f} + 20 campaign posts = ${ca:.2f}/mo worst vs net ${n:.2f} -> {(n-ca)/n*100:.0f}%")
# typical user (Creator): 15 originals, 60 replies
t=(x_cost(15,60)+GROK_PER_REPORT+0.05)*WEEKS
print(f"Typical Creator user: ${t:.2f}/mo")
# annual
for p,yr in [("Starter",70),("Creator",150),("Pro",290)]:
    o,r,extra=plans[p]; c=(x_cost(o,r)+GROK_PER_REPORT+extra)*WEEKS + CAMPAIGN[p]
    n=net_usd(yr)/12
    print(f"Annual {p} ${yr}/yr: net ${n:.2f}/mo vs worst ${c:.2f} -> {(n-c)/n*100:.0f}%")
# Credit packs (one-time, no subscription fee): 1 credit = 1 campaign post.
def net_once(price, tax=0.20):
    return price/(1+tax) - (price*0.055 + 0.40)
print(f"\nCredit worst case: ${CREDIT_COST:.2f} each")
for n, price in [(10,39),(50,149),(200,449)]:
    net=net_once(price); c=n*CREDIT_COST
    print(f"Pack {n:3} for ${price}: net ${net:.2f} vs worst ${c:.2f} -> {(net-c)/net*100:.0f}%  (${price/n:.2f}/credit)")
