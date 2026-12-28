package textnorm

import "testing"

func TestTitle(t *testing.T) {
	cases := map[string]string{
		"Amélie's Café & Bar!":                 "amelies cafe and bar",
		"Dune: Part Two":                       "dune part two",
		"  The.Matrix.Reloaded":                "the matrix reloaded",
		"Mission: Impossible – Dead Reckoning": "mission impossible dead reckoning",
		"Law&Order":                            "law and order",
	}
	for in, want := range cases {
		if got := Title(in); got != want {
			t.Errorf("Title(%q) = %q, want %q", in, got, want)
		}
	}
	if FTSQuery("dune part two") != `"dune" "part" "two"` {
		t.Fatal(FTSQuery("dune part two"))
	}
}

func TestMatchScore(t *testing.T) {
	for _, c := range []struct {
		q, title string
		want     int
	}{
		{"up", "up", 100},
		{"the godfather", "the godfather part ii", 68},
		{"godfather", "the godfather", 49},
		{"godfa", "the godfather", 29},
		{"alien", "aliens", 30},
		{"alien", "predator", 0},
	} {
		if got := MatchScore(c.q, c.title); got != c.want {
			t.Errorf("MatchScore(%q, %q) = %d, want %d", c.q, c.title, got, c.want)
		}
	}
	if MatchScore("el padrino", "the godfather", "el padrino") != 100 {
		t.Error("the best of several titles counts")
	}
	if FTSPrefixQuery("the godfa") != `"the" "godfa"*` || FTSPrefixQuery("a") != `"a"` {
		t.Errorf("prefix query: %s / %s", FTSPrefixQuery("the godfa"), FTSPrefixQuery("a"))
	}
}
