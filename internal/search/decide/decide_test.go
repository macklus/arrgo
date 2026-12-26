package decide

import (
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/search/quality"
)

func cand(title, q string, size int64, opts ...func(*Candidate)) Candidate {
	c := Candidate{Release: core.Release{Item: core.Item{Title: title, Size: size, GUID: title,
		Parsed: core.Parsed{Quality: q, Lang: "en"}}}}
	for _, o := range opts {
		o(&c)
	}
	return c
}

func profile() quality.Profile {
	return quality.Profile{Qualities: []string{"WEBDL-720p", "WEBDL-1080p", "Bluray-1080p"}, Min: "WEBDL-720p", Max: "Bluray-1080p", Upgrades: true,
		Prefer: quality.Preferences{Languages: []string{"es", "en"}, Blocked: []string{"CAM"}}}
}

func TestDecideRanksAndRejects(t *testing.T) {
	cands := []Candidate{
		cand("A.720p", "WEBDL-720p", 1<<30),
		cand("B.1080p", "WEBDL-1080p", 2<<30),
		cand("C.2160p", "WEBDL-2160p", 8<<30),
		cand("D.CAM.1080p", "WEBDL-1080p", 2<<30),
		cand("E.unknown", "", 2<<30),
		cand("F.blocked", "Bluray-1080p", 4<<30),
		cand("G.1080p.es", "WEBDL-1080p", 2<<30, func(c *Candidate) { c.Parsed.Lang = "es" }),
	}
	res := Decide(Input{Profile: profile(), Blocked: func(r core.Release) bool { return r.Title == "F.blocked" }}, cands)
	if res.Best == nil || res.Best.Title != "G.1080p.es" {
		t.Fatalf("best = %+v", res.Best)
	}
	if len(res.Ranked) != 3 || res.Ranked[1].Title != "B.1080p" || res.Ranked[2].Title != "A.720p" {
		t.Fatalf("ranked %v", res.Ranked)
	}
	reasons := map[string]string{}
	for _, r := range res.Rejections {
		reasons[r.Release.Title] = r.Reason
	}
	for _, title := range []string{"C.2160p", "D.CAM.1080p", "E.unknown", "F.blocked"} {
		if reasons[title] == "" {
			t.Errorf("%s should be rejected", title)
		}
	}
}

func TestDecideUpgradeAndSize(t *testing.T) {
	p := profile()
	p.Sizes = []quality.SizeLimit{{Quality: "Bluray-1080p", MaxMB: 50}}
	cands := []Candidate{cand("A", "WEBDL-1080p", 1<<30), cand("B", "Bluray-1080p", 20*120<<20)}
	// Holding WEBDL-1080p: A is not better, B is too big for a 120 minute movie (20 MB/min allowed up to 50: fits).
	res := Decide(Input{Profile: p, Have: "WEBDL-1080p", Minutes: 120}, cands)
	if res.Best == nil || res.Best.Title != "B" {
		t.Fatalf("best %+v, rejections %s", res.Best, Explain(res.Rejections))
	}
	res = Decide(Input{Profile: p, Have: "WEBDL-1080p", Minutes: 10}, cands)
	if res.Best != nil {
		t.Fatalf("200 MB/min is too big: %+v", res.Best)
	}
}

func TestDelayProfile(t *testing.T) {
	p := profile()
	p.DelayMin = 60
	now := time.Unix(100000, 0)
	seen := func(d time.Duration) func(*Candidate) { return func(c *Candidate) { c.SeenAt = now.Add(-d) } }
	res := Decide(Input{Profile: p, Now: now}, []Candidate{cand("A", "WEBDL-720p", 0, seen(10*time.Minute))})
	if res.Best != nil || !res.WaitUntil.Equal(now.Add(50*time.Minute)) {
		t.Fatalf("should wait 50 more minutes: %+v %v", res.Best, res.WaitUntil)
	}
	res = Decide(Input{Profile: p, Now: now}, []Candidate{cand("A", "WEBDL-720p", 0, seen(2*time.Hour))})
	if res.Best == nil {
		t.Fatal("the delay has passed")
	}
	// A release at the cutoff does not wait.
	res = Decide(Input{Profile: p, Now: now}, []Candidate{cand("B", "Bluray-1080p", 0, seen(time.Minute))})
	if res.Best == nil {
		t.Fatal("cutoff releases skip the delay")
	}
}

func TestPicker(t *testing.T) {
	pk := Picker{Profiles: func(int64) (quality.Profile, bool) { return profile(), true }}
	best, _ := pk.Pick(core.Wanted{ProfileID: 1}, []core.Release{{Item: core.Item{Title: "x", Parsed: core.Parsed{Quality: "WEBDL-720p"}}}})
	if best == nil {
		t.Fatal("picker should accept")
	}
}

// A release in the library language beats a better one in another; multi comes next; an
// upgrade must be in a preferred language.
func TestLanguageFirst(t *testing.T) {
	p := profile()
	p.Prefer.Languages = []string{"es"}
	lang := func(l string) func(*Candidate) { return func(c *Candidate) { c.Parsed.Lang = l } }
	res := Decide(Input{Profile: p}, []Candidate{
		cand("EN.Bluray", "Bluray-1080p", 4<<30),
		cand("MULTI.1080p", "WEBDL-1080p", 2<<30, lang("multi")),
		cand("ES.720p", "WEBDL-720p", 1<<30, lang("es")),
	})
	if len(res.Ranked) != 3 || res.Ranked[0].Title != "ES.720p" || res.Ranked[1].Title != "MULTI.1080p" || res.Ranked[2].Title != "EN.Bluray" {
		t.Fatalf("ranked %v", res.Ranked)
	}
	// Without a language file there is nothing to replace: the English copy is still taken.
	if res := Decide(Input{Profile: p}, []Candidate{cand("EN.Bluray", "Bluray-1080p", 4<<30)}); res.Best == nil {
		t.Fatal("no release in the language: the other one must do")
	}
	up := Decide(Input{Profile: p, Have: "WEBDL-720p"}, []Candidate{
		cand("EN.Bluray", "Bluray-1080p", 4<<30),
		cand("ES.1080p", "WEBDL-1080p", 2<<30, lang("es")),
	})
	if up.Best == nil || up.Best.Title != "ES.1080p" || len(up.Rejections) != 1 || up.Rejections[0].Release.Title != "EN.Bluray" {
		t.Fatalf("upgrade %+v %+v", up.Best, up.Rejections)
	}
}
