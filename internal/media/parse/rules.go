package parse

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/macklus/arrgo/internal/media/parse/arr"
	arrmovie "github.com/macklus/arrgo/internal/media/parse/arr/movie"
	arrtv "github.com/macklus/arrgo/internal/media/parse/arr/tv"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/macklus/arrgo/internal/core"
)

// Rule kinds.
const (
	RuleClean = "clean" // matches are removed from the name before anything else
	RuleTV    = "tv"    // episode, season and anime markers
	RuleMovie = "movie" // title and year of a movie
)

// Rule is one regular expression of the name parser. Rules of a kind are tried in
// priority order (lowest first) and the first one that yields a valid result wins.
// Patterns are case-insensitive and run on the cleaned name: extension dropped, dots
// and underscores turned into spaces ("Show.Name.S01E02.mkv" → "Show Name S01E02").
// Movie rules see brackets opened too ("Dune (2021) [1080p]" → "Dune 2021 1080p").
//
// Named groups carry the data (see Groups). Without a "title" group the title is the
// text before the match.
type Rule struct {
	ID       int64
	Kind     string
	Name     string
	Pattern  string
	Priority int
	Enabled  bool
	Builtin  bool
	Example  string // a name the rule must parse, checked on save and in tests
	// Engine runs the rule: "" arrgo's own parser (Go RE2 syntax, the groups above) or
	// sonarr / radarr, the port of their parsers (.NET syntax, their group names and
	// semantics, see internal/media/parse/arr).
	Engine string
}

// Groups lists the named groups each rule kind understands.
var Groups = map[string][]string{
	RuleClean: {},
	RuleTV: {"title", "year", "group", "season", "season_end", "episode", "episode_end", "more",
		"code", "code_end", "absolute", "air_year", "air_month", "air_day"},
	RuleMovie: {"title", "year", "group"},
}

// GroupHelp explains the named groups (shown in Settings → General → Parsing).
var GroupHelp = []struct{ Name, Help string }{
	{"title", "series or movie title (default: the text before the match)"},
	{"year", "year of the movie or series"},
	{"group", "release group"},
	{"season", "season number; alone it means a full-season pack"},
	{"season_end", "last season of a multi-season pack"},
	{"episode", "episode number (season 1 when the name has no season)"},
	{"episode_end", "last episode of a range (E01-E03)"},
	{"more", "further episodes: \"E02E03\", \"-03\", \"x03\""},
	{"code", "season and episode in one number: 102 = S01E02, 1012 = S10E12"},
	{"code_end", "last code of a range (Cap.101_103)"},
	{"absolute", "anime absolute episode number"},
	{"air_year", "air date of a daily show (with air_month and air_day)"},
	{"air_month", ""},
	{"air_day", ""},
}

// Builtin returns the rules shipped with arrgo: its own, which follow the naming schemes
// most common in scene, P2P, fansub, Spanish trackers and Telegram uploads, and the
// complete title regex lists of Sonarr and Radarr.
func Builtin() []Rule {
	return append(builtinArrgo(), arrBuiltin()...)
}

// builtinArrgo are arrgo's own rules.
func builtinArrgo() []Rule {
	b := func(kind, name string, prio int, pattern, example string) Rule {
		return Rule{Kind: kind, Name: name, Priority: prio, Pattern: pattern, Example: example, Enabled: true, Builtin: true}
	}
	const seasonWords = `Season|Series|Temporada|Temp|Saison|Staffel|Stagione|Seizoen|Sezon`
	const episodeWords = `Episodes?|Episodios?|Epis[oó]dios?|[EÉ]pisodes?|Eps?|E|Cap[ií]tulos?|Caps?|Chapters?|Folgen?|Afl(?:evering)?|Odcinek`
	return []Rule{
		// --- clean -----------------------------------------------------------------
		b(RuleClean, "site-prefix", 10,
			`^\s*(?:[\[(【]\s*(?:www\.)?[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,4}\s*[\])】]|www\.[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,4})\s*[-–_.]?\s*`,
			`[ www.Torrenting.com ] - Dune.2021.1080p.mkv`),
		b(RuleClean, "site-anywhere", 20,
			`[\[(]\s*(?:www\.)?[a-z0-9-]+\.(?:com|net|org|to|me|tv|cc|co|info|xyz|club|es|mx|li|io|vip|ws|nu|se|pw|biz)\s*[\])]|\bwww\.[a-z0-9-]+\.[a-z]{2,4}\b`,
			`Dune [BluRay 1080p][www.example.com].mkv`),
		b(RuleClean, "torrent-site-tag", 30,
			`[\[(](?:eztv(?:\.re)?|rarbg|ettv|tgx|rartv|yts(?:\.mx)?|yify|1337x|tgx)[\])]`,
			`Show.S01E01.720p.HDTV.x264-GRP[eztv]`),
		b(RuleClean, "telegram-handle", 35,
			`(?:^|[\s._\[(-])@[a-z][a-z0-9_]{3,}[\])]?`,
			`34x12 Los Simpson @La_Comunidad`),
		b(RuleClean, "edition", 40,
			`\b(?:Director'?s[\s._]Cut|Extended(?:[\s._](?:Cut|Edition))?|Unrated|Uncut|Remastered|Theatrical(?:[\s._]Cut)?|Special[\s._]Edition|Collector'?s[\s._]Edition|Criterion(?:[\s._]Collection)?|IMAX(?:[\s._]Edition)?|Anniversary[\s._]Edition|Ultimate[\s._]Edition|Final[\s._]Cut)\b`,
			`Aliens.Special.Edition.1986.1080p.BluRay.x264-GRP`),

		// --- tv --------------------------------------------------------------------
		b(RuleTV, "anime-season", 10,
			`^\[(?P<group>[^\]]+)\]\s*(?P<title>.+?)\s+S(?P<season>\d{1,2})\s+-\s+(?P<episode>\d{1,3})(?:v\d)?(?:\s|$|[\[(])`,
			`[SubsPlease] Oshi no Ko S2 - 05 (1080p) [ABCD1234].mkv`),
		b(RuleTV, "anime-absolute", 20,
			`^\[(?P<group>[^\]]+)\]\s*(?P<title>.+?)\s+-\s+(?P<absolute>\d{1,4})(?:v\d)?(?:\s|$|[\[(])`,
			`[SubsPlease] One Piece - 1093 (1080p) [ABCD1234].mkv`),
		b(RuleTV, "sxxeyy", 30,
			`\bS(?P<season>\d{1,3})[\s.]?E(?P<episode>\d{1,4})(?P<more>(?:[\s.-]?E?\d{1,4})*)\b`,
			`Show.Name.S01E02E03.1080p.WEB-DL.x264-GRP.mkv`),
		b(RuleTV, "sxx-episode-word", 40,
			`\bS(?P<season>\d{1,2})[\s.-]*(?:`+episodeWords+`)[\s.]*(?P<episode>\d{1,3})\b`,
			`Show Name S01 Ep 02 1080p`),
		b(RuleTV, "season-episode-words", 50,
			`\b(?:(?:`+seasonWords+`)[\s.]*|T)(?P<season>\d{1,2})[\s.,-]*(?:`+episodeWords+`)[\s.]*(?P<episode>\d{1,3})(?:[\s.]*(?:-|al|a|to|y|&)[\s.]*(?P<episode_end>\d{1,3}))?\b`,
			`Serie - Temporada 1 Capitulo 3 [HDTV 720p].mkv`),
		b(RuleTV, "nxnn", 60,
			`\b(?P<season>\d{1,2})x(?P<episode>\d{2,3})(?P<more>(?:[\s.]*[-x&][\s.]*(?:\d{1,2}x)?\d{2,3}\b)*)`,
			`Show Name 1x02-1x03 Title.mkv`),
		b(RuleTV, "nxnn-leading", 65,
			`^(?P<season>\d{1,2})x(?P<episode>\d{2,3})(?P<more>(?:[\s.]*[-x&][\s.]*(?:\d{1,2}x)?\d{2,3}\b)*)[\s.-]+(?P<title>[^\[(]+?)\s*(?:[\[(].*)?$`,
			`34x12 Los Simpson`),
		b(RuleTV, "cap-code", 70,
			`\bCap(?:[ií]tulo)?[\s.]*(?P<code>\d{3,4})(?:[\s._-]*(?P<code_end>\d{3,4}))?\b`,
			`Serie [HDTV 720p][Cap.101_103][AC3 5.1 Castellano]`),
		b(RuleTV, "daily-ymd", 80,
			`\b(?P<air_year>(?:19|20)\d{2})[\s.-](?P<air_month>\d{2})[\s.-](?P<air_day>\d{2})\b`,
			`The.Daily.Show.2024.01.15.720p.WEB.h264-GRP`),
		b(RuleTV, "daily-dmy", 85,
			`\b(?P<air_day>\d{2})[\s.-](?P<air_month>\d{2})[\s.-](?P<air_year>(?:19|20)\d{2})\b`,
			`The Daily Show 15-01-2024 720p`),
		b(RuleTV, "part-of", 90,
			`\b(?:Part|Pt|Parte|Episode|Ep|E)?[\s.]*(?P<episode>\d{1,2})[\s.]*of[\s.]*\d{1,2}\b`,
			`Planet.Earth.2of11.1080p.BluRay.x264-GRP`),
		b(RuleTV, "season-range", 100,
			`\bS(?P<season>\d{1,2})[\s.]*-[\s.]*S?(?P<season_end>\d{1,2})\b`,
			`Show.Name.S01-S03.1080p.BluRay.x264-GRP`),
		b(RuleTV, "season-words", 105,
			`\b(?:`+seasonWords+`|Seasons|Temporadas)[\s.]*(?P<season>\d{1,2})(?:[\s.]*(?:-|to|a|al|y|&)[\s.]*(?P<season_end>\d{1,2}))?\b`,
			`Show Name Season 2 Complete 720p`),
		b(RuleTV, "season-pack", 110,
			`\bS(?P<season>\d{1,2})\b`,
			`Show.Name.S02.1080p.WEB-DL.x264-GRP`),
		b(RuleTV, "episode-word", 120,
			`(?:^|[\s\[(-])(?:Episode|Episodio|Epis[oó]dio|[EÉ]pisode|Ep|E|Cap[ií]tulo|Cap|Chapter|Folge)[\s.]*(?P<episode>\d{1,3})\b`,
			`Show Name - Episode 5 [720p].mkv`),
		b(RuleTV, "anime-bare", 130,
			`^(?P<title>.+?)\s+-\s+(?P<absolute>\d{2,4})(?:v\d)?\s*(?:[\[(].*)?$`,
			`Show Name - 05 (1080p).mkv`),
		b(RuleTV, "title-number", 135,
			`^(?P<title>[^0-9\[(]*[a-z][^0-9\[(]*?)\s+(?P<absolute>\d{2,3})(?:v\d)?\s*(?:[\[(].*)?$`,
			`Magi Sinbad no Bouken 12`),
		b(RuleTV, "code-before-tags", 140,
			`\b(?P<code>[1-9]\d{2})\s+(?:\d{3,4}p|HDTV|PDTV|WEB|WEB-?DL|WEBRip|x26[45]|XviD|DSR)\b`,
			`Show.Name.102.HDTV.XviD-GRP`),
		b(RuleTV, "file-number", 150,
			`^(?P<episode>\d{1,3})(?:\s*[-.]\s+|\s+|$)`,
			`01 - Pilot.mkv`),

		// --- movie -----------------------------------------------------------------
		b(RuleMovie, "title-year", 10,
			`^(?P<title>.+)\s(?P<year>(?:19|20)\d{2})\b`,
			`Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.Atmos.H.264-FLUX`),
		b(RuleMovie, "title-tags", 20,
			`^(?P<title>.+?)\s+(?:2160p|1080p|1080i|720p|576p|480p|4k|uhd|web-?dl|webrip|web|bluray|blu-ray|bdrip|brrip|hdtv|dvdrip|remux|x264|x265|h264|h265|hevc|proper|repack|multi|cam|hdcam|ts|castellano|latino|spanish)\b`,
			`Dune Parte Dos [BluRay 1080p][Castellano]`),
	}
}

// compiled is a rule with its regexp and group indexes.
type compiled struct {
	Rule
	re    *regexp.Regexp
	index map[string]int
}

func (c compiled) get(s string, m []int, name string) string {
	i, ok := c.index[name]
	if !ok || m[2*i] < 0 {
		return ""
	}
	return s[m[2*i]:m[2*i+1]]
}

func (c compiled) num(s string, m []int, name string) (int, bool) {
	v := c.get(s, m, name)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

// RuleSet is a compiled, ordered set of rules.
type RuleSet struct {
	clean, tv, movie []compiled
	sonarr, radarr   []arr.Pattern // enabled rules of the Sonarr/Radarr engines, in order
	tvArr            *arrtv.Parser
	movieArr         *arrmovie.Parser
	hash             string
}

// CompileRule checks one rule: valid pattern, known groups and, if set, a matching example.
// Rules of the sonarr and radarr engines are checked with CompileArrRule.
func CompileRule(r Rule) (compiled, error) {
	if r.Engine != EngineArrgo {
		_, err := CompileArrRule(r)
		return compiled{Rule: r}, err
	}
	known, ok := Groups[r.Kind]
	if !ok {
		return compiled{}, fmt.Errorf("unknown kind %q: use clean, tv or movie", r.Kind)
	}
	if strings.TrimSpace(r.Pattern) == "" {
		return compiled{}, fmt.Errorf("empty pattern")
	}
	re, err := regexp.Compile("(?i)" + r.Pattern)
	if err != nil {
		return compiled{}, err
	}
	c := compiled{Rule: r, re: re, index: map[string]int{}}
	for i, name := range re.SubexpNames() {
		if name == "" {
			continue
		}
		if !slices.Contains(known, name) {
			return compiled{}, fmt.Errorf("group %q is not understood by %s rules", name, r.Kind)
		}
		c.index[name] = i
	}
	switch r.Kind {
	case RuleTV:
		if !hasAny(c.index, "season", "episode", "code", "absolute", "air_year") {
			return compiled{}, fmt.Errorf("a tv rule needs one of the groups season, episode, code, absolute or air_year")
		}
		if hasAny(c.index, "air_year") && !(hasAny(c.index, "air_month") && hasAny(c.index, "air_day")) {
			return compiled{}, fmt.Errorf("air_year needs air_month and air_day")
		}
	}
	return c, nil
}

func hasAny(m map[string]int, names ...string) bool {
	for _, n := range names {
		if _, ok := m[n]; ok {
			return true
		}
	}
	return false
}

// CheckRule validates a rule like CompileRule and runs its example through it alone
// (after the active clean rules).
func CheckRule(r Rule) error {
	if r.Engine != EngineArrgo {
		return checkArrRule(r)
	}
	c, err := CompileRule(r)
	if err != nil {
		return err
	}
	if r.Example == "" {
		return nil
	}
	set := &RuleSet{clean: Rules().clean}
	switch r.Kind {
	case RuleClean:
		if !c.re.MatchString(stripExt(r.Example)) {
			return fmt.Errorf("the example does not match")
		}
	case RuleTV:
		set.tv = []compiled{c}
		if _, _, ok := set.parseTV(r.Example, true); !ok {
			return fmt.Errorf("the example does not parse as an episode or season with this rule")
		}
	case RuleMovie:
		set.movie = []compiled{c}
		if _, _, ok := set.parseMovie(r.Example); !ok {
			return fmt.Errorf("the example does not parse as a movie with this rule")
		}
	}
	return nil
}

// Compile builds a rule set from enabled rules. Invalid rules are skipped and returned
// as errors so the caller can report them.
func Compile(rules []Rule) (*RuleSet, []error) {
	rs := &RuleSet{}
	var errs []error
	sorted := slices.Clone(rules)
	slices.SortStableFunc(sorted, func(a, b Rule) int {
		if a.Priority != b.Priority {
			return a.Priority - b.Priority
		}
		return int(a.ID - b.ID)
	})
	h := sha256.New()
	for _, r := range sorted {
		if !r.Enabled {
			continue
		}
		c, err := CompileRule(r)
		if err != nil {
			errs = append(errs, fmt.Errorf("parse rule %s: %w", r.Name, err))
			continue
		}
		fmt.Fprintf(h, "%s\x00%s\x00%d\x00%s\x00", r.Kind, r.Engine, r.Priority, r.Pattern)
		switch r.Engine {
		case EngineSonarr:
			rs.sonarr = append(rs.sonarr, arr.Pattern{Name: r.Name, Expr: r.Pattern})
			continue
		case EngineRadarr:
			rs.radarr = append(rs.radarr, arr.Pattern{Name: r.Name, Expr: r.Pattern})
			continue
		}
		switch r.Kind {
		case RuleClean:
			rs.clean = append(rs.clean, c)
		case RuleTV:
			rs.tv = append(rs.tv, c)
		case RuleMovie:
			rs.movie = append(rs.movie, c)
		}
	}
	rs.hash = hex.EncodeToString(h.Sum(nil))[:16]
	rs.buildArr()
	return rs, errs
}

// Hash identifies the behaviour of the set: it changes when a rule is added, removed,
// enabled, reordered or edited.
func (rs *RuleSet) Hash() string { return rs.hash }

var (
	active     atomic.Pointer[RuleSet]
	generation atomic.Int64
)

func init() {
	rs, errs := Compile(Builtin())
	if len(errs) > 0 {
		panic(errs[0])
	}
	active.Store(rs)
}

// Rules returns the active rule set.
func Rules() *RuleSet { return active.Load() }

// Use activates a rule set. gen is a counter bumped each time the rules change, so
// CurrentVersion grows and indexed items are parsed again.
func Use(rs *RuleSet, gen int64) {
	active.Store(rs)
	generation.Store(gen)
}

// CurrentVersion is stored with every indexed item: the parser code version combined
// with the rules generation. Items with a lower value are parsed again.
func CurrentVersion() int {
	return Version*100000 + int(generation.Load()%100000)
}

// applyClean removes what the clean rules match.
func (rs *RuleSet) applyClean(raw string) string {
	for _, c := range rs.clean {
		raw = c.re.ReplaceAllString(raw, " ")
	}
	return strings.TrimSpace(reSpaces.ReplaceAllString(raw, " "))
}

func stripExt(raw string) string {
	return strings.TrimSpace(reExt.ReplaceAllString(strings.TrimSpace(raw), ""))
}

// Explanation is what every parser makes of one name (Settings → General → Parsing → Test).
type Explanation struct {
	Cleaned   string // after the clean rules and separators
	TV        core.Parsed
	TVRule    string
	TVOK      bool
	Movie     core.Parsed
	MovieRule string
	MovieOK   bool
	Path      core.Parsed // TVPath: the name read as a file path
	PathOK    bool
}

// Explain parses a name with the active rules and says which rule matched.
func Explain(name string) Explanation {
	rs := Rules()
	e := Explanation{Cleaned: Clean(rs.applyClean(stripExt(name)))}
	var info tvInfo
	e.TV, info, e.TVOK = rs.parseTV(name, false)
	e.TVRule = info.rule
	e.Movie, e.MovieRule, e.MovieOK = rs.parseMovie(name)
	e.Path, e.PathOK = TVPath(name)
	return e
}
