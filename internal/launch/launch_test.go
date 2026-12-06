package launch

import "testing"

func TestFinish(t *testing.T) {
	l := Launch{Post: &Post{Views: 1000}, Rows: []Row{
		{Username: "a", Views: 100, Engagements: 5, Followers: 10},
		{Username: "b", Views: 300, Engagements: 9, Followers: 20},
		{Username: "A", Views: 100, Engagements: 7, Followers: 10},
	}}
	l.Finish()
	if l.Rows[0].Username != "b" || l.Rows[1].Engagements != 7 {
		t.Fatalf("order %+v", l.Rows)
	}
	tt := l.Totals
	if tt.Quotes != 3 || tt.Accounts != 2 || tt.Views != 500 || tt.Engagements != 21 || tt.ExtraReach != 50 || tt.TopSharePct != 60 || tt.FollowersSum != 30 {
		t.Fatalf("totals %+v", tt)
	}
}
