package tone

import (
	"testing"

	"amplifly/internal/model"
)

func TestAnalyze(t *testing.T) {
	posts := []model.Post{
		{ID: "1", Kind: model.KindPost, Text: "In today's fast-paced world, observability is a game-changer."},
		{ID: "2", Kind: model.KindReply, Text: "@a great point!"},
		{ID: "3", Kind: model.KindReply, Text: "@b 🔥🔥"},
		{ID: "4", Kind: model.KindReply, Text: "@c great thread! observability is so important for every team, thanks for sharing"},
		{ID: "5", Kind: model.KindReply, Text: "@d great thread! observability is so important for every devops team, thanks for sharing"},
		{ID: "6", Kind: model.KindReply, Text: "@e we hit the same conntrack limit, bumping nf_conntrack_max fixed it"},
		{ID: "7", Kind: model.KindPost, Text: "k8s tip: set PodDisruptionBudgets before node upgrades"},
	}
	r := Analyze(posts)
	if r.Checked != 7 {
		t.Fatalf("checked = %d", r.Checked)
	}
	if r.AIPhrasePosts != 1 {
		t.Errorf("ai phrase posts = %d, want 1", r.AIPhrasePosts)
	}
	if r.GenericReplies != 2 {
		t.Errorf("generic replies = %d, want 2", r.GenericReplies)
	}
	if r.RepeatedReplies != 2 {
		t.Errorf("repeated replies = %d, want 2", r.RepeatedReplies)
	}
	if r.Flagged != 5 {
		t.Errorf("flagged = %d, want 5", r.Flagged)
	}
	if r.Score != 29 { // 2 of 7 clean
		t.Errorf("score = %d, want 29", r.Score)
	}
}
