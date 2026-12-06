package insights

import (
	"strings"
	"testing"

	"amplifly/internal/stats"
)

func TestTopicStatsCountsInCode(t *testing.T) {
	posts := []stats.PostLite{{ID: "a", Impressions: 100}, {ID: "b", Impressions: 300}, {ID: "c", Impressions: 50}, {ID: "d", Impressions: 9000}}
	got := TopicStats(map[string]string{"a": "Cloud costs", "b": "cloud costs", "c": "Memes", "x": "Ghost"}, posts)
	if len(got) != 2 || got[0].Name != "Cloud costs" || got[0].Count != 2 || got[0].AvgImpressions != 200 || got[1].Name != "Memes" {
		t.Fatalf("%+v", got)
	}
	if got[0].Enough {
		t.Fatal("2 posts shouldn't count as enough data")
	}
}

func TestCleanLabel(t *testing.T) {
	for in, want := range map[string]string{"  AI   agents ": "AI agents", "Top 10 tools": "", "one two three four five": "one two three four"} {
		if got := cleanLabel(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestFromGrokTopicsAndIdeas(t *testing.T) {
	f := Facts{Posts: 5, Stats: stats.Stats{Posts: []stats.PostLite{{ID: "1", Impressions: 10}, {ID: "2", Impressions: 30}}}}
	var o grokOut
	o.Niche = "DevOps"
	o.Topics = append(o.Topics, struct {
		ID    string `json:"id"`
		Topic string `json:"topic"`
	}{"1", "Kubernetes"}, struct {
		ID    string `json:"id"`
		Topic string `json:"topic"`
	}{"99", "Invented"})
	o.Ideas = []Idea{{Hook: "h", BasedOn: "2", Topic: "AI agents"}, {Hook: "h2", BasedOn: "nope", Topic: "Top 5 things"}}
	in := fromGrok(o, f)
	if in.Niche != "DevOps" || len(in.Topics) != 1 || in.Topics[0].Name != "Kubernetes" {
		t.Fatalf("topics %+v", in.Topics)
	}
	if in.Ideas[0].BasedOn != "2" || in.Ideas[1].BasedOn != "" || in.Ideas[1].Topic != "" {
		t.Fatalf("ideas %+v", in.Ideas)
	}
}

func TestReadyPostsCountAndLength(t *testing.T) {
	f := Facts{Posts: 2, Stats: stats.Stats{Posts: []stats.PostLite{{ID: "1"}}}}
	long := strings.Repeat("x", MaxPostLen+1)
	o := grokOut{Ideas: []Idea{{Post: "first line\nsecond"}, {Post: long}, {Hook: "hook only"}, {Post: "fourth"}}}
	in := fromGrok(o, f)
	if len(in.Ideas) != 2 || in.Ideas[0].Hook != "first line" || in.Ideas[1].Post != "hook only" {
		t.Fatalf("%+v", in.Ideas)
	}
	if !strings.Contains(promptFor(14), "Give exactly 14 ideas") || !strings.Contains(promptFor(0), `"ideas": []`) {
		t.Fatal("prompt post count")
	}
	if got := Rules(Facts{Posts: 0}).Ideas; len(got) != 0 {
		t.Fatalf("starter got ideas: %v", got)
	}
}
