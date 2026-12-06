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
		t.Fatal("min > max debería fallar")
	}
}

func TestAccept(t *testing.T) {
	p := abc()
	cases := []struct {
		have, cand string
		proper     bool
		want       bool
	}{
		{"", "A", false, true},  // sin fichero, mínima vale
		{"", "D", false, false}, // por encima de max
		{"A", "B", false, true}, // upgrade
		{"B", "C", false, true}, // upgrade hasta el cutoff
		{"C", "C", false, false},
		{"C", "C", true, true},   // proper con cutoff alcanzado
		{"B", "B", false, false}, // igual, no
		{"B", "B", true, true},   // proper
		{"B", "A", false, false}, // peor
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
		t.Fatal("con cutoff B no se sube a C")
	}
}
