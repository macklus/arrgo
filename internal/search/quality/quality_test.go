package quality

import "testing"

func abc() Profile {
	return Profile{Name: "test", Qualities: []string{"A", "B", "C", "D"}, Min: "A", Max: "C", Upgrades: true}
}

func TestValidate(t *testing.T) {
	if err := abc().Validate(); err != nil {
		t.Fatal(err)
	}
	bad := abc()
	bad.Min, bad.Max = "C", "A"
	if bad.Validate() == nil {
		t.Fatal("min > max should fail")
	}
	bad = abc()
	bad.Qualities = append(bad.Qualities, "A")
	if bad.Validate() == nil {
		t.Fatal("repeated quality should fail")
	}
	bad = abc()
	bad.Sizes = []SizeLimit{{Quality: "Z"}}
	if bad.Validate() == nil {
		t.Fatal("size limit on unknown quality should fail")
	}
}

func TestAccept(t *testing.T) {
	p := abc()
	cases := []struct {
		have, cand string
		proper     bool
		want       bool
	}{
		{"", "A", false, true},  // no file, the minimum is fine
		{"", "D", false, false}, // above max
		{"A", "B", false, true}, // upgrade
		{"B", "C", false, true}, // upgrade up to the cutoff
		{"C", "C", false, false},
		{"C", "C", true, true},   // proper with the cutoff reached
		{"B", "B", false, false}, // same quality, no
		{"B", "B", true, true},   // proper
		{"B", "A", false, false}, // worse
	}
	for _, c := range cases {
		got, why := p.Accept(c.have, c.cand, c.proper)
		if got != c.want {
			t.Errorf("have=%q cand=%q proper=%v: got %v (%s)", c.have, c.cand, c.proper, got, why)
		}
	}
}

func TestCutoffBelowMax(t *testing.T) {
	p := abc()
	p.Cutoff = "B"
	if ok, _ := p.Accept("B", "C", false); ok {
		t.Fatal("with cutoff B there is no upgrade to C")
	}
}

func TestUpgradesDisabled(t *testing.T) {
	p := abc()
	p.Upgrades = false
	if ok, _ := p.Accept("A", "C", false); ok {
		t.Fatal("upgrades are disabled")
	}
}

func TestSizeOK(t *testing.T) {
	p := abc()
	p.Sizes = []SizeLimit{{Quality: "B", MinMB: 10, MaxMB: 100}}
	if ok, _ := p.SizeOK("B", 50<<20, 0); !ok {
		t.Fatal("50 MB fits")
	}
	if ok, _ := p.SizeOK("B", 5<<20, 0); ok {
		t.Fatal("5 MB is too small")
	}
	if ok, _ := p.SizeOK("B", 200*100<<20, 100); ok {
		t.Fatal("200 MB/min is too big")
	}
	if ok, _ := p.SizeOK("A", 1, 0); !ok {
		t.Fatal("no limit for A")
	}
}

func TestScaleFor(t *testing.T) {
	if ScaleFor("music")[0] != "MP3-192" || ScaleFor("book")[3] != "epub" || ScaleFor("movie")[0] != "SDTV" {
		t.Fatal("ScaleFor is wrong")
	}
}
