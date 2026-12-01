package validate

import "testing"

func facts(t *testing.T) *Facts {
	t.Helper()
	f, err := FromAny(map[string]any{
		"impressions":     254712,
		"avg":             15349,
		"er_pct":          3.8,
		"image_avg":       32873,
		"text_avg":        12403,
		"delta_pct":       46,
		"followers_delta": -12,
		"label":           "8 PM–12 AM",
		"post":            "25 kubernetes interview questions",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.AddRatioGroup(32873, 12403) // image vs text average impressions
	return f
}

func TestAcceptsRealNumbers(t *testing.T) {
	f := facts(t)
	ok := []string{
		"You got 254.7k impressions this week, up 46% on last week.",
		"Your average was 15,349 per post.",
		"Engagement rate was 3.8%.",
		"Images averaged 32,873 vs 12,403 for text.",
		"Post between 8 PM and 12 AM.",
		"Your post with 25 kubernetes interview questions flopped.",
		"Images did about 3x better than text.", // 32873/12403 = 2.65 -> 3
		"Your top 3 posts were all images.",
		"Check your k8s posts.",
	}
	for _, s := range ok {
		if p := f.Check(s); len(p) > 0 {
			t.Errorf("rejected valid text %q: %v", s, p)
		}
	}
}

func TestRejectsMadeUpNumbers(t *testing.T) {
	f := facts(t)
	bad := []string{
		"You got 260k impressions.",            // wrong rounding
		"Engagement rate was 4.2%.",            // not in facts
		"Your average was 15,000 per post.",    // approximated
		"Images did 5x better than text.",      // wrong ratio
		"Your top post did 20x your average.",  // ratio not from a comparable group
		"Impressions were down 46% this week.", // wrong direction
		"You gained 120 followers.",            // invented
	}
	for _, s := range bad {
		if p := f.Check(s); len(p) == 0 {
			t.Errorf("accepted invented number in %q", s)
		}
	}
}
