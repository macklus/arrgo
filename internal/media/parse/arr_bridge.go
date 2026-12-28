package parse

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/parse/arr"
	"github.com/macklus/arrgo/internal/media/parse/arr/group"
	"github.com/macklus/arrgo/internal/media/parse/arr/language"
	arrmovie "github.com/macklus/arrgo/internal/media/parse/arr/movie"
	"github.com/macklus/arrgo/internal/media/parse/arr/quality"
	arrtv "github.com/macklus/arrgo/internal/media/parse/arr/tv"
)

// Rule engines.
const (
	EngineArrgo  = ""       // arrgo's own rules (Go RE2, the groups of Groups)
	EngineSonarr = "sonarr" // Sonarr's TV title regexes, run by the port of its parser
	EngineRadarr = "radarr" // Radarr's movie title regexes, run by the port of its parser
)

// arrPriority places the Sonarr/Radarr rules after arrgo's in Settings → General → Parsing; within
// an engine the priority keeps the upstream order.
const arrPriority = 1000

func init() {
	// The ports ask the quality and release group parsers what they need (upstream
	// QualityParser.ParseQualityName and ReleaseGroupParser.ParseReleaseGroup).
	arrtv.QualityKnown = quality.Known
	arrmovie.QualityKnown = quality.KnownMovie
	arrmovie.ParseReleaseGroup = group.ParseMovie
}

// arrBuiltin turns the upstream title regex lists into builtin rules. The IgnoreCase
// option becomes an inline (?i), so the stored pattern is complete.
func arrBuiltin() []Rule {
	var out []Rule
	add := func(engine, kind string, pats []arr.Pattern) {
		for i, p := range pats {
			expr := p.Expr
			if p.IgnoreCase {
				expr = "(?i)" + expr
			}
			out = append(out, Rule{Kind: kind, Engine: engine, Name: engine + " " + p.Name, Pattern: expr,
				Priority: arrPriority + i, Enabled: true, Builtin: true})
		}
	}
	add(EngineSonarr, RuleTV, arrtv.TitlePatterns())
	add(EngineRadarr, RuleMovie, arrmovie.TitlePatterns())
	return out
}

// CompileArrRule checks a rule of the sonarr or radarr engine: its kind and pattern.
func CompileArrRule(r Rule) (arr.Pattern, error) {
	switch {
	case r.Engine == EngineSonarr && r.Kind != RuleTV:
		return arr.Pattern{}, fmt.Errorf("sonarr rules are tv rules")
	case r.Engine == EngineRadarr && r.Kind != RuleMovie:
		return arr.Pattern{}, fmt.Errorf("radarr rules are movie rules")
	case r.Engine != EngineSonarr && r.Engine != EngineRadarr:
		return arr.Pattern{}, fmt.Errorf("unknown engine %q: use sonarr or radarr", r.Engine)
	case strings.TrimSpace(r.Pattern) == "":
		return arr.Pattern{}, fmt.Errorf("empty pattern")
	}
	p := arr.Pattern{Name: r.Name, Expr: r.Pattern}
	if _, err := p.Compile(); err != nil {
		return p, err
	}
	return p, nil
}

// checkArrRule validates a sonarr/radarr rule and parses its example with it alone.
func checkArrRule(r Rule) error {
	p, err := CompileArrRule(r)
	if err != nil || r.Example == "" {
		return err
	}
	if r.Engine == EngineSonarr {
		ps, _ := arrtv.New([]arr.Pattern{p})
		if _, ok := ps.ParseTitle(r.Example); !ok {
			return fmt.Errorf("the example does not parse with this rule")
		}
		return nil
	}
	pm, _ := arrmovie.New([]arr.Pattern{p})
	if _, ok := pm.ParseMovieTitle(r.Example, false); !ok {
		return fmt.Errorf("the example does not parse with this rule")
	}
	return nil
}

// buildArr builds the Sonarr/Radarr parsers from the enabled rules of their engines.
func (rs *RuleSet) buildArr() {
	if len(rs.sonarr) > 0 {
		rs.tvArr, _ = arrtv.New(rs.sonarr)
	}
	if len(rs.radarr) > 0 {
		rs.movieArr, _ = arrmovie.New(rs.radarr)
	}
}

// sonarrMatch is the rule and [subgroup] of a Sonarr result.
type sonarrMatch struct{ rule, subGroup string }

// sonarrTV parses an episode or season release with the Sonarr port (title and numbers;
// enrichTV adds quality, languages and group to the reading that wins).
func (rs *RuleSet) sonarrTV(raw string) (core.Parsed, sonarrMatch, bool) {
	none := core.Parsed{Kind: core.KindTV}
	if rs.tvArr == nil {
		return none, sonarrMatch{}, false
	}
	info, ok := rs.tvArr.ParseTitle(raw)
	if !ok || info == nil {
		return none, sonarrMatch{}, false
	}
	p := core.Parsed{Kind: core.KindTV, Title: strings.TrimSpace(info.SeriesTitleInfo.TitleWithoutYear), Year: info.SeriesTitleInfo.Year,
		AirDate: info.AirDate, FullSeason: info.FullSeason}
	if p.Title == "" {
		p.Title = strings.TrimSpace(info.SeriesTitle)
	}
	p.Title = strings.TrimSpace(strings.Trim(Clean(p.Title), "-"))
	if len(info.Seasons) > 0 {
		p.Season = info.Seasons[0]
	}
	if len(info.Episodes) > 0 {
		p.Episodes = append([]int(nil), info.Episodes...)
		p.Episode = p.Episodes[0]
	}
	if len(info.Absolute) > 0 {
		p.Absolute = info.Absolute[0]
	}
	if p.AirDate != "" {
		p.Season = 0
	}
	if len(info.Absolute) > 0 && len(info.Episodes) == 0 && info.SubGroup == "" && info.SeriesTitleInfo.Year > 0 {
		// "The Daily Show 2024 13 45": a year in the title and a bare trailing number is
		// not an anime episode; Sonarr would only accept it for an anime it knows.
		return none, sonarrMatch{}, false
	}
	if looksLikeYear(p, info.Pattern) {
		// Sonarr reads "Dune.2021.1080p" as S20E21 or episode 2021; it then checks the
		// series against its library, arrgo also uses the parse to tell movies from TV.
		return none, sonarrMatch{}, false
	}
	return p, sonarrMatch{rule: info.Pattern, subGroup: info.SubGroup}, true
}

// enrichTV completes an episode reading (either parser's): upstream quality, languages
// and group, the [subgroup] of anime releases, and arrgo's web-rip guess for fansubs.
func enrichTV(raw string, p *core.Parsed, subGroup string) {
	captured := p.Group
	enrich(raw, p, false)
	switch {
	case subGroup != "":
		p.Group = subGroup
	case validGroup(captured):
		p.Group = captured // the group an arrgo rule captured ("[Group] Show - 05")
	}
	if (subGroup != "" || p.Absolute > 0) && !HasSource(Clean(raw)) {
		// Fansub releases rarely name their source: they are web rips (arrgo's choice;
		// Sonarr calls them HDTV).
		p.Quality = "WEBDL-" + strconv.Itoa(max(Resolution(Clean(raw)), 720)) + "p"
	}
}

// looksLikeYear reports a Sonarr result whose only numbers are a year: a 4-digit
// season+episode code (1103/1113 naming) or a 4-digit absolute number between 1900 and 2099.
func looksLikeYear(p core.Parsed, pattern string) bool {
	year := func(n int) bool { return n >= 1900 && n <= 2099 }
	switch {
	case strings.Contains(pattern, "1103/1113") && year(p.Season*100+p.Episode):
		return true
	case p.Absolute > 0 && p.Season == 0 && len(p.Episodes) == 0 && year(p.Absolute):
		return true
	}
	return false
}

// radarrMovie parses a movie release with the Radarr port.
func (rs *RuleSet) radarrMovie(raw string) (core.Parsed, string, bool) {
	if rs.movieArr == nil {
		return core.Parsed{Kind: core.KindMovie}, "", false
	}
	info, ok := rs.movieArr.ParseMovieTitle(raw, false)
	if !ok || info == nil || info.PrimaryMovieTitle() == "" {
		return core.Parsed{Kind: core.KindMovie}, "", false
	}
	p := core.Parsed{Kind: core.KindMovie, Title: movieTitle(info.PrimaryMovieTitle()), Year: info.Year}
	if p.Title == "" {
		return core.Parsed{Kind: core.KindMovie}, "", false
	}
	if validGroup(info.ReleaseGroup) {
		p.Group = info.ReleaseGroup
	}
	return p, rs.ruleName(info.Pattern), true
}

var reAKAWord = regexp.MustCompile(`(?i)\s+a\.?k\.?a\.?\s+`)

// movieTitle tidies Radarr's title: an alternative title after "AKA" and an unclosed
// bracket left by the title regex ("Dune [4K" of "Dune [4K][2021]") are cut.
func movieTitle(t string) string {
	if loc := reAKAWord.FindStringIndex(t); loc != nil && loc[0] > 0 {
		t = t[:loc[0]]
	}
	if i := strings.IndexAny(t, "[{"); i > 0 && !strings.ContainsAny(t[i:], "]}") {
		t = t[:i]
	}
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(t), "-"))
}

// ruleName is the rule name of a matched upstream pattern (the name is stored as is).
func (rs *RuleSet) ruleName(pattern string) string { return pattern }

// enrich fills quality, codec, audio, languages, subtitles, group and PROPER of a release
// read by the Sonarr/Radarr ports: upstream quality, language and group parsers first,
// arrgo's detection where they find nothing.
func enrich(raw string, p *core.Parsed, movie bool) {
	Common(raw, p) // codec, audio, subtitles, group, PROPER, and arrgo's language
	var q quality.Model
	var langs []language.Language
	var grp string
	if movie {
		q, langs, grp = quality.ParseMovie(raw), language.ParseMovie(raw), group.ParseMovie(raw)
	} else {
		q, langs, grp = quality.ParseTV(raw), language.ParseTV(raw), group.ParseTV(raw)
	}
	p.Quality = q.Arrgo()
	if q.SourceDetectionSource != quality.DetectedName && q.ResolutionDetectionSource != quality.DetectedName {
		p.Quality = "" // a guess from the file extension alone (".mkv"): arrgo leaves it unknown
	}
	if p.Quality == "" {
		p.Quality = VideoQuality(Clean(raw))
	}
	if q.Revision.Version > 1 || q.Revision.Real > 0 || q.Revision.IsRepack {
		p.Proper = true
	}
	// arrgo's language words know Spanish trackers and ignore subtitle words; the
	// upstream parser knows many more languages.
	if l := detectedLanguage(withoutSubs(Clean(raw))); l != "" {
		p.Lang = l
	} else if l := language.Primary(langs); l != "" {
		p.Lang = l
	}
	if validGroup(grp) {
		p.Group = grp
	}
	if !validGroup(p.Group) {
		p.Group = ""
	}
}

// validGroup rejects "groups" that are release tags ("DL" of WEB-DL, "x265", "1080p").
func validGroup(g string) bool {
	if g == "" {
		return false
	}
	switch strings.ToLower(g) {
	case "dl", "web", "rip", "hd", "sd", "uhd", "hdr", "dv", "proper", "repack", "internal",
		"audio", "dual", "latino", "castellano", "spanish", "multi", "subs", "vose": // Dual-Audio, Multi-Subs
		return false
	}
	return Codec(g) == "" && Resolution(g) == 0 && !HasSource(g) && Audio(g) == ""
}

// detectedLanguage is Language without the English default ("" when nothing is said).
func detectedLanguage(t string) string {
	for _, l := range langWords {
		if l.re.MatchString(t) {
			return l.lang
		}
	}
	return ""
}
