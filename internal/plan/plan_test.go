package plan

import (
	"strings"
	"testing"
)

func TestTotalsDestinationAndDM(t *testing.T) {
	p := &Plan{Name: "Ledgerly Launch!", Product: "Ledgerly", Link: "https://ledgerly.com/?ref=x", Budget: 1000, LaunchDate: "2027-01-12"}
	for _, c := range []Creator{{Handle: "a", MedianViews: 10000, PriceLow: 60, PriceHigh: 150}, {Handle: "b", MedianViews: 5000}, {Handle: "c"}} {
		if err := p.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Add(Creator{Handle: "A"}); err != nil || len(p.Creators) != 3 {
		t.Fatal("duplicate handle added")
	}
	if p.Add(Creator{Handle: "bad handle!"}) == nil {
		t.Fatal("bad handle accepted")
	}
	p.Creators[0].Status, p.Creators[0].Fee = Agreed, 600
	p.Creators[1].Status, p.Creators[1].Fee = Paid, 500
	p.Creators[2].Status = Dropped
	tt := p.Totals()
	if tt.Creators != 2 || tt.Agreed != 2 || tt.Committed != 1100 || tt.ExpectedViews != 15000 || !tt.OverBudget || tt.Left != -100 {
		t.Fatalf("totals %+v", tt)
	}
	if cpm := int(tt.CPM*100 + .5); cpm != 7333 {
		t.Fatalf("cpm %v", tt.CPM)
	}
	d := p.Destination(p.Creators[0])
	for _, want := range []string{"ref=x", "utm_source=x", "utm_medium=creator", "utm_campaign=ledgerly-launch", "utm_content=a"} {
		if !strings.Contains(d, want) {
			t.Fatalf("destination %s missing %s", d, want)
		}
	}
	dm := p.OutreachDM(p.Creators[0])
	if !strings.Contains(dm, "Ledgerly") || !strings.Contains(dm, "Jan 12") || !strings.Contains(dm, "$60–150") || !strings.Contains(dm, "marked as an ad") {
		t.Fatalf("dm: %s", dm)
	}
	p.Creators[1].PostURL = "https://x.com/b/status/123456"
	if got := p.PostLinks(); got != "https://x.com/b/status/123456 $500" {
		t.Fatalf("post links %q", got)
	}
}

func TestCleanLinkAndDate(t *testing.T) {
	if l, err := CleanLink("ledgerly.com"); err != nil || l != "https://ledgerly.com" {
		t.Fatal(l, err)
	}
	for _, bad := range []string{"javascript:alert(1)", "https://user:pw@x.com", "notalink", "ftp://a.com"} {
		if _, err := CleanLink(bad); err == nil {
			t.Fatalf("%s accepted", bad)
		}
	}
	if CleanDate("2027-02-30") != "" || CleanDate("2027-01-12") != "2027-01-12" {
		t.Fatal("date")
	}
}
