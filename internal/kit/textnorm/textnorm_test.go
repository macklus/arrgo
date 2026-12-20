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
