// Package decide picks the best release for a wanted entity: rejections first
// (quality outside the profile, blocklist, size, blocked words), then the ranking
// (quality, PROPER, preferred language/codec/group, seeders, age) and the delay profile.
package decide

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Candidate is a release plus the time arrgo first saw it (for the delay profile).
type Candidate struct {
	core.Release
	SeenAt time.Time
	// Bonus is added to the score by the caller (e.g. season packs when a whole season is missing).
	Bonus int
}

// Input is what the decider needs besides the candidates.
type Input struct {
	Profile quality.Profile
	Have    string // current quality, "" without a file
	Minutes int    // runtime for size limits (0 = unknown)
	Blocked func(core.Release) bool
	Now     time.Time
}

// Result of a decision.
type Result struct {
	Best       *core.Release
	Ranked     []core.Release // accepted candidates, best first
	Rejections []core.Rejection
	// WaitUntil is set when the best candidate is below the cutoff and the delay has not passed.
	WaitUntil time.Time
}

func wordRe(w string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(^|[^a-z0-9])` + regexp.QuoteMeta(w) + `($|[^a-z0-9])`)
}

// Decide filters and ranks the candidates.
func Decide(in Input, cands []Candidate) Result {
	if in.Now.IsZero() {
		in.Now = time.Now()
	}
	var res Result
	var ok []Candidate
	blockedWords := make([]*regexp.Regexp, 0, len(in.Profile.Prefer.Blocked))
	for _, w := range in.Profile.Prefer.Blocked {
		if w = strings.TrimSpace(w); w != "" {
			blockedWords = append(blockedWords, wordRe(w))
		}
	}
	reject := func(c Candidate, why string) {
		res.Rejections = append(res.Rejections, core.Rejection{Release: c.Release, Reason: why})
	}
outer:
	for _, c := range cands {
		p := c.Parsed
		if p.Quality == "" {
			reject(c, "unknown quality")
			continue
		}
		for _, re := range blockedWords {
			if re.MatchString(c.Title) {
				reject(c, "blocked word in the title")
				continue outer
			}
		}
		if in.Blocked != nil && in.Blocked(c.Release) {
			reject(c, "in the blocklist")
			continue
		}
		if accept, why := in.Profile.Accept(in.Have, p.Quality, p.Proper); !accept {
			reject(c, why)
			continue
		}
		// A better copy nobody can follow never replaces the file there is.
		if in.Have != "" && len(in.Profile.Prefer.Languages) > 0 && langBonus(in.Profile.Prefer.Languages, p.Lang) == 0 {
			reject(c, "upgrade not in a preferred language ("+strings.Join(in.Profile.Prefer.Languages, ", ")+")")
			continue
		}
		if c.Size > 0 {
			if fits, why := in.Profile.SizeOK(p.Quality, c.Size, in.Minutes); !fits {
				reject(c, why)
				continue
			}
		}
		c.Score = score(in.Profile, c) + c.Bonus
		ok = append(ok, c)
	}
	sort.SliceStable(ok, func(i, j int) bool {
		if ok[i].Score != ok[j].Score {
			return ok[i].Score > ok[j].Score
		}
		return ok[i].PublishedAt.After(ok[j].PublishedAt)
	})
	for _, c := range ok {
		res.Ranked = append(res.Ranked, c.Release)
	}
	if len(ok) == 0 {
		return res
	}
	best := ok[0]
	if in.Profile.DelayMin > 0 && !in.Profile.CutoffMet(best.Parsed.Quality) {
		first := best.SeenAt
		for _, c := range ok {
			if !c.SeenAt.IsZero() && (first.IsZero() || c.SeenAt.Before(first)) {
				first = c.SeenAt
			}
		}
		until := first.Add(time.Duration(in.Profile.DelayMin) * time.Minute)
		if in.Now.Before(until) {
			res.WaitUntil = until
			return res
		}
	}
	r := best.Release
	res.Best = &r
	return res
}

// score ranks accepted releases. The preferred languages come first (a release in the library
// language beats a better one nobody can follow; a multi-language one comes next), then
// quality; the other preferences break ties.
func score(p quality.Profile, c Candidate) int {
	s := (p.Rank(c.Parsed.Quality) + 1) * 1_000_000
	if c.Parsed.Proper {
		s += 100_000
	}
	s += langBonus(p.Prefer.Languages, c.Parsed.Lang)
	s += prefBonus(p.Prefer.Codecs, c.Parsed.Codec, 10_000)
	s += prefBonus(p.Prefer.Groups, c.Parsed.Group, 5_000)
	if c.Seeders > 0 {
		s += min(int(math.Log2(float64(c.Seeders)+1)*100), 2_000)
	}
	return s
}

// langBonus puts the releases in a preferred language above every quality: the first
// language most, the next ones less; "multi" (several audio tracks, usually with the local
// one) half of the first unless it is named itself.
func langBonus(prefs []string, lang string) int {
	const full = 1_000_000_000
	if b := prefBonus(prefs, lang, full); b > 0 || !strings.EqualFold(lang, "multi") || len(prefs) == 0 {
		return b
	}
	return full / 2
}

// prefBonus gives the first preference the full bonus, the next ones less, others none.
func prefBonus(prefs []string, v string, full int) int {
	i := slices.IndexFunc(prefs, func(p string) bool { return strings.EqualFold(strings.TrimSpace(p), v) })
	if i < 0 || v == "" {
		return 0
	}
	return full * (len(prefs) - i) / len(prefs)
}

// Explain renders rejections for logs and the interactive search.
func Explain(rs []core.Rejection) string {
	var b strings.Builder
	for _, r := range rs {
		fmt.Fprintf(&b, "%s: %s\n", r.Release.Title, r.Reason)
	}
	return b.String()
}

// Picker adapts Decide to core.Decider using a profile lookup.
type Picker struct {
	Profiles func(id int64) (quality.Profile, bool)
	Blocked  func(core.Release) bool
}

var _ core.Decider = Picker{}

// Pick implements core.Decider.
func (pk Picker) Pick(w core.Wanted, rels []core.Release) (*core.Release, []core.Rejection) {
	prof, ok := pk.Profiles(w.ProfileID)
	if !ok {
		return nil, nil
	}
	cands := make([]Candidate, len(rels))
	for i, r := range rels {
		cands[i] = Candidate{Release: r}
	}
	res := Decide(Input{Profile: prof, Have: w.CurrentQuality, Blocked: pk.Blocked}, cands)
	return res.Best, res.Rejections
}
