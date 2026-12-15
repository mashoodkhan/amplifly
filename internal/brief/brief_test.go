package brief

import "testing"

func TestParseDropsInventedNumbers(t *testing.T) {
	in := Input{Product: "Ledgerly, AI bookkeeping", Notes: "Free for 14 days", Creators: []Creator{{Handle: "DevGuy"}}}
	out, err := parse(`{"brief":"Key messages\n- AI bookkeeping for founders\n- Saves 10 hours a week\n- Free for 14 days","angles":[{"handle":"@devguy","angle":"Show how you closed your books"},{"handle":"stranger","angle":"x"},{"handle":"devguy2","angle":"y"}]}`, in)
	if err != nil {
		t.Fatal(err)
	}
	if want := "Key messages\n- AI bookkeeping for founders\n- Free for 14 days"; out.Brief != want {
		t.Fatalf("brief = %q", out.Brief)
	}
	if out.Angles["devguy"] == "" || len(out.Angles) != 1 {
		t.Fatalf("angles = %v", out.Angles)
	}
}

func TestParseKeywords(t *testing.T) {
	got, err := parseKeywords(`{"keywords":["AI code review","#cursor","ai","cursor","<script>","claude code"]}`)
	if err != nil || len(got) != 3 || got[0] != "ai code review" || got[1] != "cursor" || got[2] != "claude code" {
		t.Fatalf("%q %v", got, err)
	}
}
