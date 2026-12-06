// Package sample generates realistic made-up data for demos and tests.
package sample

import (
	"amplifly/internal/algo"
	"context"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"amplifly/internal/insights"
	"amplifly/internal/model"
	"amplifly/internal/report"
	"amplifly/internal/stats"
	"amplifly/internal/tone"
	"amplifly/internal/window"
)

type original struct {
	day, hour int
	format    model.Format
	kind      model.Kind
	text      string
	impr      int64
	er        float64 // engagement rate 0..1
	bookmarks float64 // share of engagements
}

var originals = []original{
	{0, 21, model.FormatImage, model.KindPost, "kubernetes explained to my mom:\n\npods = tiffin boxes\nnodes = the delivery guys\nscheduler = the aunty deciding who gets which box\n\nshe now understands k8s better than my manager", 48210, 0.052, 0.18},
	{0, 10, model.FormatText, model.KindPost, "hot take: most teams don't need a service mesh. you need fewer services.", 9120, 0.031, 0.05},
	{1, 20, model.FormatText, model.KindThread, "I cut our AWS bill by 38% without touching a single line of app code.\n\nhere's exactly what we changed (thread) 🧵", 31480, 0.044, 0.41},
	{1, 13, model.FormatLink, model.KindPost, "new blog post: terraform state locking, explained properly", 1880, 0.012, 0.10},
	{2, 9, model.FormatText, model.KindPost, "In today's fast-paced cloud landscape, observability is a game-changer for every engineering team.", 2140, 0.009, 0.02},
	{2, 22, model.FormatImage, model.KindPost, "me explaining to the PM why the 'small config change' took down prod for 40 minutes", 22760, 0.061, 0.06},
	{3, 19, model.FormatText, model.KindPost, "what's one devops tool you stopped using this year and why?", 7340, 0.058, 0.03},
	{3, 11, model.FormatLink, model.KindPost, "free guide: 25 kubernetes interview questions (link in bio)", 2390, 0.015, 0.22},
	{4, 21, model.FormatText, model.KindThread, "the 5 SRE habits that took me from on-call panic to sleeping through the night 🧵", 18930, 0.039, 0.37},
	{4, 8, model.FormatText, model.KindPost, "good morning to everyone except the engineer who set TTL to 0", 5410, 0.035, 0.02},
	{5, 12, model.FormatVideo, model.KindPost, "30 second demo: rolling back a bad deploy with argo rollouts", 6880, 0.027, 0.20},
	{6, 20, model.FormatImage, model.KindPost, "devops roadmap 2027, the honest version (no, you don't need to learn 40 tools)", 27650, 0.048, 0.39},
}

var replyTargets = []struct {
	user  string
	reach int64 // typical impressions of a reply to this account
	pcr   float64
}{
	{"k8s_weekly", 2400, 0.006}, {"cloud_native_daily", 1900, 0.009}, {"aws_builders", 3100, 0.004},
	{"devopsdiaries", 900, 0.008}, {"sre_memes", 1500, 0.003}, {"techtwitter_in", 700, 0.002},
}

var goodReplies = []string{
	"we hit the same issue, turned out to be conntrack table limits on the nodes. bumping nf_conntrack_max fixed it",
	"counterpoint: helm is fine, it's the 900-line values files that are the problem",
	"the real cost saver for us was spot instances for CI runners, cut that bill by more than half",
	"this is why I always set PodDisruptionBudgets before doing node upgrades, learned it the hard way",
	"argo rollouts with analysis templates saved us twice last month, highly recommend",
	"karpenter consolidation is great until it evicts your one stateful pod at 3am",
	"we moved alerts from 'cpu > 80%' to SLO burn rate and pages dropped massively",
	"terraform import blocks in 1.5+ made this so much less painful",
}

var genericReplies = []string{"great point!", "so true 🔥", "this is gold", "100%", "well said", "love this", "🔥🔥", "facts"}

var templated = []string{
	"great thread! observability is so important for every team, thanks for sharing this",
	"great thread! observability is so important for every devops team, thanks for sharing this",
	"great thread! observability is so important for every engineering team, thanks for sharing this",
}

// Week returns made-up posts for the window, plus an account snapshot.
func Week(w model.Window, loc *time.Location) ([]model.Post, model.Account) {
	rng := rand.New(rand.NewSource(42))
	var posts []model.Post
	id := 1987000000000000000
	next := func() string { id += 7919; return fmt.Sprint(id) }

	for _, o := range originals {
		t := w.Start.In(loc).AddDate(0, 0, o.day).Add(time.Duration(o.hour)*time.Hour + time.Duration(rng.Intn(50))*time.Minute)
		eng := int64(float64(o.impr) * o.er)
		bm := int64(float64(eng) * o.bookmarks)
		rp := int64(float64(eng) * 0.12)
		rep := int64(float64(eng) * 0.10)
		likes := eng - bm - rp - rep
		p := model.Post{
			ID: next(), Text: o.text, CreatedAt: t.UTC(), Kind: o.kind, Format: o.format,
			Impressions: o.impr, Likes: likes, Reposts: rp, Replies: rep, Bookmarks: bm,
			ProfileClicks:     int64(float64(o.impr) * (0.004 + rng.Float64()*0.004)),
			HasPrivateMetrics: true,
		}
		p.ConversationID = p.ID
		if o.format == model.FormatLink {
			p.LinkClicks = int64(float64(o.impr) * 0.02)
		}
		posts = append(posts, p)
		if o.kind == model.KindThread {
			for k := 0; k < 4; k++ {
				posts = append(posts, model.Post{ID: next(), Text: fmt.Sprintf("%d/ ...", k+2), CreatedAt: t.Add(time.Duration(k+1) * time.Minute).UTC(),
					Kind: model.KindThreadPart, Format: model.FormatText, ConversationID: p.ID,
					Impressions: o.impr / int64(4+k*3), Likes: int64(float64(o.impr) * 0.002), HasPrivateMetrics: true})
			}
		}
	}

	addReply := func(text string, ti int, impr int64, pcr float64) {
		tg := replyTargets[ti]
		t := w.Start.In(loc).AddDate(0, 0, rng.Intn(7)).Add(time.Duration(8+rng.Intn(15))*time.Hour + time.Duration(rng.Intn(60))*time.Minute)
		eng := int64(float64(impr) * (0.01 + rng.Float64()*0.02))
		posts = append(posts, model.Post{ID: next(), Text: "@" + tg.user + " " + text, CreatedAt: t.UTC(),
			Kind: model.KindReply, Format: model.FormatText, InReplyToUserID: fmt.Sprint(1000 + ti), InReplyToUsername: tg.user,
			Impressions: impr, Likes: eng, Replies: eng / 8, ProfileClicks: int64(float64(impr) * pcr), HasPrivateMetrics: true})
	}
	for i, txt := range goodReplies {
		ti := i % 3
		tg := replyTargets[ti]
		addReply(txt, ti, tg.reach+int64(rng.Intn(1800)), tg.pcr*1.6)
	}
	for i := 0; i < 26; i++ {
		ti := 3 + rng.Intn(3)
		addReply(genericReplies[rng.Intn(len(genericReplies))], ti, 60+int64(rng.Intn(240)), 0.001)
	}
	for i, txt := range templated {
		addReply(txt, i%6, 150+int64(rng.Intn(200)), 0.002)
	}
	for i := 0; i < 10; i++ {
		ti := rng.Intn(3)
		tg := replyTargets[ti]
		addReply(goodReplies[(i+3)%len(goodReplies)][:40]+"... same here honestly", ti, tg.reach/3+int64(rng.Intn(500)), tg.pcr)
	}

	acct := model.Account{ID: "1", Username: "sample_creator", Name: "Sample Creator", Followers: 12480, Following: 610}
	return posts, acct
}

// Report builds the full sample report (rule-based insights, validated).
func Report(now time.Time, loc *time.Location) (*report.Report, error) {
	w := window.Weekly(now, loc)
	posts, acct := Week(w, loc)
	prev := &stats.Summary{Impressions: 174300, EngagementRatePct: 3.1, ProfileClicks: 1210, Originals: 10, Replies: 41, Followers: 12105}
	st := stats.Compute(stats.Input{Posts: posts, Account: acct, Window: w, Loc: loc, Prev: prev})
	tr := tone.Analyze(posts)
	wr := &insights.Writer{}
	in, err := wr.Write(context.Background(), insights.Facts{Window: window.Label(w), Niche: "devops", Stats: st, Tone: tr})
	if err != nil {
		return nil, err
	}
	// What the AI would add: a topic per post (counted in code) and a plan
	// that reuses winning patterns on nearby topics.
	topicOf := []string{"Kubernetes basics", "Tooling opinions", "Cloud costs", "Terraform", "Observability",
		"On-call humour", "Tooling opinions", "Kubernetes basics", "SRE habits", "On-call humour", "Deploys", "Career roadmaps"}
	byText := map[string]string{}
	labels := map[string]string{}
	for i, o := range originals {
		for _, p := range st.Posts {
			if strings.HasPrefix(strings.Join(strings.Fields(o.text), " "), strings.TrimSuffix(p.Text, "…")) {
				labels[p.ID] = topicOf[i]
				byText[o.text[:12]] = p.ID
			}
		}
	}
	in.Niche = "DevOps"
	in.Topics = insights.TopicStats(labels, st.Posts)
	from := func(prefix string) string { return byText[prefix[:12]] }
	in.Ideas = []insights.Idea{
		{Topic: "AI agents for infra", Format: "image", BasedOn: from("kubernetes explained"),
			Post: "ai agents explained to my mom:\n\nagent = the intern\ntools = the keys we gave the intern\nguardrails = the aunty watching the intern\n\nshe now trusts the aunty more than the intern. honestly same",
			Why:  "Your family-analogy post was your best. Same format, on the topic everyone in tech is asking about."},
		{Topic: "Cloud costs", Format: "thread", BasedOn: from("I cut our AWS"),
			Post: "we cut our LLM API bill by [your %] without switching models.\n\nno magic. just 4 boring changes 🧵",
			Why:  "Before/after cost threads got you the most saves. LLM bills are the new AWS bill."},
		{Topic: "Developer careers", Format: "image", BasedOn: from("devops roadmap"),
			Post: "platform engineering roadmap, the honest version:\n\n1. linux + networking\n2. one cloud, properly\n3. terraform\n4. ci/cd you actually understand\n5. then kubernetes\n\nyou don't need k8s on day one",
			Why:  "Your honest-roadmap post got lots of saves. Platform engineering is the next step for your audience."},
		{Topic: "AI in dev workflows", Format: "image", BasedOn: from("me explaining to the PM"),
			Post: "me explaining to the PM why the AI-written PR needs three more days of review",
			Why:  "Relatable work memes got you reposts. AI coding is where your audience's daily pain is now."},
		{Topic: "Engineering leadership", Format: "text", BasedOn: from("what's one devops tool"),
			Post: "what's one meeting you stopped going to this year, and did anyone notice?",
			Why:  "Your question post got the most replies per view. Same format, a topic seniors love to argue about."},
		{Topic: "Observability", Format: "text", BasedOn: from("kubernetes explained"),
			Post: "observability explained to my dad:\n\nlogs = the diary\nmetrics = the BP machine\ntraces = following the delivery guy on the app\n\nhe asked why we need all three. good question dad",
			Why:  "Analogy posts are your strongest pattern. Observability is close to your niche but fresh."},
		{Topic: "Cloud costs", Format: "text", BasedOn: from("I cut our AWS"),
			Post: "the cheapest server is the one you turned off.\n\nwhat's the most expensive thing you found running that nobody remembered starting?",
			Why:  "Cost stories get saves; ending on a question gets replies too."},
		{Topic: "Developer careers", Format: "text", BasedOn: from("devops roadmap"),
			Post: "unpopular opinion: the fastest way to learn devops is to break your own homelab every weekend.\n\ncerts come later",
			Why:  "Honest takes on learning paths get saved and argued with."},
		{Topic: "AI agents for infra", Format: "text", BasedOn: from("what's one devops tool"),
			Post: "would you let an AI agent run terraform apply in prod?\n\nyes / no / only with [your guardrail]",
			Why:  "Question format got you the most replies; AI agents in infra splits people."},
		{Topic: "On-call humour", Format: "image", BasedOn: from("me explaining to the PM"),
			Post: "my pager at 3am vs me pretending i didn't hear it",
			Why:  "On-call memes are trending in your niche and match your meme posts."},
		{Topic: "Platform engineering", Format: "thread", BasedOn: from("devops roadmap"),
			Post: "an internal developer platform in plain words 🧵\n\nit's not a portal. it's the paved road so devs ship without asking you for every bucket",
			Why:  "Explainer threads did well for you; IDPs are what your audience is being asked to build."},
		{Topic: "Security basics", Format: "text", BasedOn: from("kubernetes explained"),
			Post: "secrets management explained to my cousin:\n\nthe password is in a locked box\nthe key is with the bank\nand the bank only opens for people on the list\n\nhe said 'so why is it in your slack'",
			Why:  "Your analogy pattern again, on a topic every team gets wrong."},
		{Topic: "AI in dev workflows", Format: "text", BasedOn: from("what's one devops tool"),
			Post: "what's one thing you stopped doing by hand this year because AI does it better?",
			Why:  "Your question posts start conversations; AI workflow is what people want to compare."},
		{Topic: "Engineering leadership", Format: "image", BasedOn: from("me explaining to the PM"),
			Post: "me: it's a 5 minute fix\nalso me 3 days later: so about that 5 minute fix",
			Why:  "Self-deprecating work memes got you reposts all week."},
	}
	for i := range in.Ideas {
		in.Ideas[i].Hook = strings.SplitN(in.Ideas[i].Post, "\n", 2)[0]
	}
	in.NicheTrends = []string{
		"Relatable on-call and outage memes are getting the most reposts",
		"Cost-cutting breakdowns with real before/after numbers in the hook",
		"Short opinion posts on tooling that invite people to disagree",
	}
	return &report.Report{
		ID: "sample", UserID: acct.ID, Username: acct.Username, Name: acct.Name,
		WindowKey: w.Key, WindowLabel: window.Label(w), Timezone: loc.String(),
		GeneratedAt: now, Stats: st, Tone: tr, Insights: in, Sample: true,
		Competitors: sampleCompetitors(w, loc),
		Algo:        algo.BriefFor(algo.Seed(), now, 5),
	}, nil
}

// sampleCompetitors are made-up rival accounts for the sample report.
func sampleCompetitors(w model.Window, loc *time.Location) []stats.Competitor {
	at := func(d, h int) time.Time { return w.Start.AddDate(0, 0, d).Add(time.Duration(h) * time.Hour) }
	mk := func(user, name string, followers int64, posts []model.Post) stats.Competitor {
		return stats.Compare(model.Account{Username: user, Name: name, Followers: followers}, posts, false, loc)
	}
	return []stats.Competitor{
		mk("k8s_kate", "Kate", 18400, []model.Post{
			{ID: "s901", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at(0, 15), Impressions: 41200, Likes: 1310, Reposts: 220, Bookmarks: 610,
				Text: "kubectl get pods\n\nme at 3am pretending i understand why it's CrashLoopBackOff"},
			{ID: "s902", Kind: model.KindThread, Format: model.FormatText, CreatedAt: at(2, 14), Impressions: 15800, Likes: 380, Bookmarks: 520, Text: "how we cut our EKS bill by 38% 🧵"},
			{ID: "s903", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at(4, 16), Impressions: 22100, Likes: 640, Reposts: 90, Text: "terraform plan: 0 to change\nterraform apply: 14 destroyed"},
			{ID: "s904", Kind: model.KindPost, Format: model.FormatImage, CreatedAt: at(5, 9), Impressions: 9800, Likes: 210, Text: "the 5 stages of a production incident"},
		}),
		mk("cloudcostguy", "Cloud Cost Guy", 6900, []model.Post{
			{ID: "s911", Kind: model.KindPost, Format: model.FormatLink, CreatedAt: at(1, 8), Impressions: 2100, Likes: 22, Text: "new blog: 9 ways to cut your AWS bill"},
			{ID: "s912", Kind: model.KindPost, Format: model.FormatText, CreatedAt: at(3, 13), Impressions: 6400, Likes: 140, Bookmarks: 95, Text: "NAT gateways are the most expensive thing nobody looks at"},
		}),
	}
}
