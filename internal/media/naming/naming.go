// Package naming renders where arrgo puts new files: one pattern per media kind, a path
// relative to the root folder made of literal text and {variables}, e.g.
// "{year}/{title}" for movies or "{author}/{series}/{title}" for books.
//
// The last segment is the file name (the extension is added) for movies, series and books;
// albums and games keep the names of their files, so their pattern names the folder only.
//
// An empty variable disappears with the " - " just before it, brackets left empty go away and
// so does a folder left empty: "{author}/{series}/{title}" without a series is
// "Author/Title". Numbers take a zero padding: {absolute:000} is "011"; season and episode
// numbers have two digits at least.
package naming

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/platform"
)

// Level says what a variable belongs to: the item (its folder), the season or the file.
type Level int

const (
	Item Level = iota
	Season
	File
)

// Var is a variable of a pattern.
type Var struct {
	Name  string
	Help  string
	Level Level
	// Number: {name:00} pads it with zeros.
	Number bool
}

// Spec is what a kind can name.
type Spec struct {
	Kind    core.MediaKind
	Default string // the names arrgo always used
	Vars    []Var
	// FileNamed: the last segment names the file. Otherwise files keep their own names.
	FileNamed bool
	// Needs are the variables of which the pattern must use one, so items (or episodes)
	// never share a file.
	Needs []string
	// Sample is the item the preview renders; SampleChild the episode, SampleFile the
	// file of an album or game.
	Sample      core.Entity
	SampleChild *core.Entity
	SampleFile  string
	SampleExt   string
	Quality     string
}

var idVars = func(provs ...string) []Var {
	out := []Var{}
	for _, p := range provs {
		out = append(out, Var{Name: p + "_id", Help: "The " + strings.ToUpper(p) + " id"})
	}
	return append(out, Var{Name: "id_tag", Help: "The provider id as Plex and Jellyfin read it: {" + provs[0] + "-123}"})
}

var specs = map[core.MediaKind]Spec{
	core.KindMovie: {
		Kind:      core.KindMovie,
		Default:   "{title} ({year}) {id_tag}/{title} ({year}) [{quality}]",
		FileNamed: true,
		Needs:     []string{"title", "original_title"},
		Vars: append([]Var{
			{Name: "title", Help: "Title (in the library language when it is forced)"},
			{Name: "original_title", Help: "Original title"},
			{Name: "year", Help: "Year", Number: true},
			{Name: "collection", Help: "Collection or saga (TMDB), e.g. Dune Collection"},
		}, append(idVars("tmdb", "imdb"), Var{Name: "quality", Help: "Quality of the file, e.g. WEBDL-1080p", Level: File})...),
		Sample: core.Entity{Kind: core.KindMovie, Title: "Dune: Part Two", Year: 2024,
			IDs:   map[string]string{"tmdb": "693134", "imdb": "tt15239678"},
			Extra: map[string]string{"original_title": "Dune: Part Two", "collection": "Dune Collection"}},
		SampleExt: ".mkv", Quality: "WEBDL-1080p",
	},
	core.KindTV: {
		Kind:      core.KindTV,
		Default:   "{title} ({year})/Season {season}/{title} - S{season}E{episode} - {episode_title}",
		FileNamed: true,
		Needs:     []string{"episode_code", "episode", "absolute", "air_date"},
		Vars: append([]Var{
			{Name: "title", Help: "Series title"},
			{Name: "original_title", Help: "Original series title"},
			{Name: "year", Help: "Year the series started", Number: true},
		}, append(idVars("tvdb", "tmdb", "imdb"),
			Var{Name: "season", Help: "Season number, two digits at least: 02", Level: Season, Number: true},
			Var{Name: "season_folder", Help: "Season 02, or Specials for season 0", Level: Season},
			Var{Name: "episode", Help: "Episode number, two digits at least: 05 (05-E06 for a file holding several)", Level: File, Number: true},
			Var{Name: "episode_code", Help: "S02E05 (S02E05-E06 for several, the date for daily shows, plus the absolute number for anime)", Level: File},
			Var{Name: "episode_title", Help: "Episode title (empty when a file holds several)", Level: File},
			Var{Name: "air_date", Help: "Air date, 2005-11-01", Level: File},
			Var{Name: "absolute", Help: "Absolute episode number (anime)", Level: File, Number: true},
			Var{Name: "quality", Help: "Quality of the file", Level: File},
		)...),
		Sample: core.Entity{Kind: core.KindTV, Title: "The Office", Year: 2005,
			IDs: map[string]string{"tvdb": "73244", "tmdb": "2316", "imdb": "tt0386676"}, Extra: map[string]string{"original_title": "The Office"}},
		SampleChild: &core.Entity{Kind: core.KindTV, Title: "Halloween", Season: 2, Episode: 5,
			Extra: map[string]string{"air_date": "2005-10-18", "absolute": "11"}},
		SampleExt: ".mkv", Quality: "HDTV-720p",
	},
	core.KindBook: {
		Kind:      core.KindBook,
		Default:   "{author}/{title} ({year})/{title}",
		FileNamed: true,
		Needs:     []string{"title"},
		Vars: []Var{
			{Name: "author", Help: "Author (Unknown Author when nobody knows)"},
			{Name: "series", Help: "Series the book belongs to (BookBrainz)"},
			{Name: "title", Help: "Title"},
			{Name: "year", Help: "Year", Number: true},
			{Name: "publisher", Help: "Publisher"},
			{Name: "format", Help: "File format: epub, pdf…", Level: File},
		},
		Sample: core.Entity{Kind: core.KindBook, Title: "The Final Empire", Year: 2006,
			Extra: map[string]string{"author": "Brandon Sanderson", "series": "Mistborn", "publisher": "Tor Books"}},
		SampleExt: ".epub", Quality: "epub",
	},
	core.KindMusic: {
		Kind:    core.KindMusic,
		Default: "{artist}/{album} ({year})",
		Needs:   []string{"album"},
		Vars: []Var{
			{Name: "artist", Help: "Artist (Unknown Artist when nobody knows)"},
			{Name: "album", Help: "Album"},
			{Name: "year", Help: "Year", Number: true},
			{Name: "type", Help: "Album, EP, Single…"},
		},
		Sample:     core.Entity{Kind: core.KindMusic, Title: "Discovery", Year: 2001, Extra: map[string]string{"artist": "Daft Punk", "type": "Album"}},
		SampleFile: "01 - One More Time.flac",
	},
	core.KindGame: {
		Kind:    core.KindGame,
		Default: "{platform}/{title} ({year})",
		Needs:   []string{"title"},
		Vars: []Var{
			{Name: "platform", Help: "Platform (Other platforms when unknown)"},
			{Name: "title", Help: "Title"},
			{Name: "year", Help: "Year", Number: true},
		},
		Sample:     core.Entity{Kind: core.KindGame, Title: "Hollow Knight", Year: 2017, Extra: map[string]string{"platform": "switch"}},
		SampleFile: "Hollow Knight.nsp",
	},
}

// Kinds are the kinds with a pattern, in the order the settings show them.
var Kinds = []core.MediaKind{core.KindMovie, core.KindTV, core.KindMusic, core.KindBook, core.KindGame}

// For returns the spec of a kind.
func For(k core.MediaKind) (Spec, bool) {
	s, ok := specs[k]
	return s, ok
}

// SettingKey is the settings key of a kind's pattern ("" = the default).
func SettingKey(k core.MediaKind) string { return "naming." + string(k) }

// Pattern returns p cleaned, or the default when it is empty.
func (s Spec) Pattern(p string) string {
	if p = Clean(p); p == "" {
		return s.Default
	}
	return p
}

// Clean trims spaces and slashes around the pattern and its segments.
func Clean(p string) string {
	parts := strings.Split(strings.ReplaceAll(strings.TrimSpace(p), `\`, "/"), "/")
	out := parts[:0]
	for _, s := range parts {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "/")
}

func (s Spec) variable(name string) (Var, bool) {
	i := slices.IndexFunc(s.Vars, func(v Var) bool { return v.Name == name })
	if i < 0 {
		return Var{}, false
	}
	return s.Vars[i], true
}

var reVar = regexp.MustCompile(`\{([a-z_]+)(?::(0+))?\}`)

// token is a piece of a segment: literal text or a variable.
type token struct {
	text string // literal
	name string // variable
	pad  int
}

func tokens(seg string) []token {
	var out []token
	last := 0
	for _, m := range reVar.FindAllStringSubmatchIndex(seg, -1) {
		if m[0] > last {
			out = append(out, token{text: seg[last:m[0]]})
		}
		t := token{name: seg[m[2]:m[3]]}
		if m[4] >= 0 {
			t.pad = m[5] - m[4]
		}
		out = append(out, t)
		last = m[1]
	}
	if last < len(seg) {
		out = append(out, token{text: seg[last:]})
	}
	return out
}

// Validate says what is wrong with a pattern ("" is the default: always valid).
func (s Spec) Validate(p string) error {
	p = Clean(p)
	if p == "" {
		return nil
	}
	if strings.Contains(p, "..") {
		return errors.New("a pattern cannot use ..")
	}
	var unknown []string
	used := map[string]bool{}
	for _, seg := range strings.Split(p, "/") {
		rest := reVar.ReplaceAllString(seg, "")
		if strings.ContainsAny(rest, "{}") {
			return fmt.Errorf("check the braces in %q: variables look like {title}", seg)
		}
		for _, t := range tokens(seg) {
			if t.name == "" {
				continue
			}
			v, ok := s.variable(t.name)
			switch {
			case !ok:
				unknown = append(unknown, "{"+t.name+"}")
			case t.pad > 0 && !v.Number:
				return fmt.Errorf("{%s} is not a number: only numbers take :00", t.name)
			}
			used[t.name] = true
		}
	}
	if len(unknown) > 0 {
		return fmt.Errorf("unknown variable %s", strings.Join(unknown, ", "))
	}
	if !slices.ContainsFunc(s.Needs, func(n string) bool { return used[n] }) {
		names := make([]string, len(s.Needs))
		for i, n := range s.Needs {
			names[i] = "{" + n + "}"
		}
		return fmt.Errorf("use %s so that no two %s share a name", strings.Join(names, " or "), plural(s.Kind))
	}
	if s.FileNamed && !strings.Contains(p, "/") {
		return errors.New("put the files in a folder: at least one / before the file name")
	}
	// A folder named after the file or season while the item folder comes later would mix items.
	segs := strings.Split(p, "/")
	folders := segs
	if s.FileNamed {
		folders = segs[:len(segs)-1]
	}
	inner := false
	for _, seg := range folders {
		lvl := s.level(seg)
		if lvl == File {
			return fmt.Errorf("%q names a folder after the file: put those variables in the last part", seg)
		}
		if lvl == Item && inner {
			return fmt.Errorf("%q comes after the season folder: put the series folders first", seg)
		}
		inner = inner || lvl == Season
	}
	return nil
}

func plural(k core.MediaKind) string {
	switch k {
	case core.KindTV:
		return "episodes"
	case core.KindMusic:
		return "albums"
	}
	return string(k) + "s"
}

// level is the deepest level of the variables of a segment.
func (s Spec) level(seg string) Level {
	l := Item
	for _, t := range tokens(seg) {
		if v, ok := s.variable(t.name); ok && v.Level > l {
			l = v.Level
		}
	}
	return l
}

// split cuts a pattern into the item folder (the first folders that only use the item's
// variables) and the rest (season folders and the file name).
func (s Spec) split(p string) (item, rest []string) {
	segs := strings.Split(s.Pattern(p), "/")
	if !s.FileNamed {
		return segs, nil
	}
	n := 0
	for n < len(segs)-1 && s.level(segs[n]) == Item {
		n++
	}
	return segs[:n], segs[n:]
}

// FolderDepth is how many folders the item folder has in the pattern (at least one).
func (s Spec) FolderDepth(p string) int {
	item, _ := s.split(p)
	return max(1, len(item))
}

// Values are the values of the variables.
type Values map[string]string

var reEmptyBrackets = regexp.MustCompile(`\(\s*\)|\[\s*\]|\{\s*\}`)

// MaxSegment is the longest folder or file name arrgo writes, in bytes, before the extension:
// file systems stop at 255 (encrypted Synology shares at 143), and temporary names add a few.
const MaxSegment = 110

// render fills one segment, shortening its longest value (an episode title, say) when the
// name would be longer than MaxSegment.
func render(seg string, v Values) string {
	out := renderFull(seg, v)
	for try := 0; len(out) > MaxSegment && try < 4; try++ {
		longest := ""
		for _, t := range tokens(seg) {
			if t.name != "" && len(v[t.name]) > len(v[longest]) {
				longest = t.name
			}
		}
		if longest == "" {
			break
		}
		cut := len(v[longest]) - (len(out) - MaxSegment)
		w := Values{}
		for k, val := range v {
			w[k] = val
		}
		w[longest] = strings.TrimRight(cutUTF8(v[longest], max(cut, 0)), " -–_.,")
		v, out = w, renderFull(seg, w)
	}
	return strings.TrimRight(cutUTF8(out, MaxSegment), " -–_.")
}

// cutUTF8 keeps at most n bytes of s without splitting a character.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func renderFull(seg string, v Values) string {
	var b strings.Builder
	for _, t := range tokens(seg) {
		if t.name == "" {
			b.WriteString(t.text)
			continue
		}
		val := v[t.name]
		if val == "" {
			// "Show - S01E01-E02 - {episode_title}": the separator goes with the value.
			s := strings.TrimRight(b.String(), " ")
			if strings.HasSuffix(s, " -") || strings.HasSuffix(s, " –") {
				b.Reset()
				b.WriteString(strings.TrimRight(s[:len(s)-2], " "))
			}
			continue
		}
		if t.pad > 0 {
			if n, err := strconv.Atoi(val); err == nil {
				val = fmt.Sprintf("%0*d", t.pad, n)
			}
		}
		b.WriteString(val)
	}
	out := reEmptyBrackets.ReplaceAllString(b.String(), "")
	out = strings.Join(strings.Fields(out), " ")
	out = strings.Trim(out, " -–_")
	return strings.TrimRight(out, ".")
}

func join(segs []string, v Values) string {
	var out []string
	for _, s := range segs {
		if r := render(s, v); r != "" {
			out = append(out, r)
		}
	}
	return strings.Join(out, "/")
}

// Folder is the folder of a new item inside its root folder.
func (s Spec) Folder(p string, v Values) string {
	item, _ := s.split(p)
	return join(item, v)
}

// Inside is the path of a file inside the item folder, without the extension (named kinds).
func (s Spec) Inside(p string, v Values) string {
	_, rest := s.split(p)
	if len(rest) > 0 && render(rest[len(rest)-1], v) == "" {
		// The file would have no name (an original title nobody knows): the default one.
		_, def := s.split(s.Default)
		rest = append(append([]string{}, rest[:len(rest)-1]...), def[len(def)-1])
	}
	return join(rest, v)
}

// Preview is where the sample item lands: the root folder, the folders and the file.
func (s Spec) Preview(p, root string) string {
	v := s.SampleValues()
	rel := s.Folder(p, v)
	if s.FileNamed {
		rel += "/" + s.Inside(p, v) + s.SampleExt
	} else {
		rel += "/" + s.SampleFile
	}
	root = strings.TrimRight(root, "/")
	if root == "" {
		root = "/data/media/" + string(s.Kind)
	}
	return root + "/" + rel
}

// SampleValues are the values of the sample item.
func (s Spec) SampleValues() Values {
	var eps []core.Entity
	if s.SampleChild != nil {
		eps = []core.Entity{*s.SampleChild}
	}
	return s.Values(s.Sample, eps, s.Quality)
}

// Values are the values of an item of this kind (the series of episodes) with the episodes a
// file holds and its quality.
func (s Spec) Values(e core.Entity, eps []core.Entity, quality string) Values {
	e.Kind = s.Kind
	return ValuesFor(e, eps, quality)
}

func safe(s string) string { return media.SafeName(s) }

// ValuesFor are the values of an item (the series of episodes) with the episodes a file holds
// and its quality.
func ValuesFor(e core.Entity, eps []core.Entity, quality string) Values {
	v := Values{"year": "", "quality": safe(quality)}
	if e.Year > 0 {
		v["year"] = strconv.Itoa(e.Year)
	}
	for _, p := range []string{"tmdb", "imdb", "tvdb"} {
		v[p+"_id"] = safe(e.IDs[p])
	}
	v["original_title"] = safe(e.Extra["original_title"])
	switch e.Kind {
	case core.KindMovie:
		v["title"] = safe(media.NameTitle(e))
		v["collection"] = safe(e.Extra["collection"])
		v["id_tag"] = media.IDTag(e.IDs, "tmdb", "imdb")
	case core.KindTV:
		v["title"] = safe(media.NameTitle(e))
		v["id_tag"] = media.IDTag(e.IDs, "tvdb", "tmdb", "imdb")
		if len(eps) > 0 {
			episodeValues(v, e, eps)
		}
	case core.KindBook:
		v["title"] = safe(e.Title)
		v["author"] = orDefault(safe(e.Extra["author"]), "Unknown Author")
		v["series"] = safe(e.Extra["series"])
		v["publisher"] = safe(e.Extra["publisher"])
		v["format"] = safe(quality)
	case core.KindMusic:
		v["album"] = safe(e.Title)
		v["artist"] = orDefault(safe(e.Extra["artist"]), "Unknown Artist")
		v["type"] = safe(e.Extra["type"])
	case core.KindGame:
		v["title"] = safe(media.NameTitle(e))
		v["platform"] = "Other platforms"
		if slug := e.Extra["platform"]; slug != "" {
			v["platform"] = safe(platform.Name(slug))
		}
	}
	return v
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// episodeValues fills the season and episode variables of a file holding eps (sorted).
func episodeValues(v Values, series core.Entity, eps []core.Entity) {
	first, last := eps[0], eps[len(eps)-1]
	// Season and episode take two digits at least, as players expect (S02E05); {season:000}
	// pads more.
	v["season"] = fmt.Sprintf("%02d", first.Season)
	v["season_folder"] = fmt.Sprintf("Season %02d", first.Season)
	if first.Season == 0 {
		v["season_folder"] = "Specials"
	}
	v["episode"] = fmt.Sprintf("%02d", first.Episode)
	if len(eps) > 1 {
		v["episode"] += fmt.Sprintf("-E%02d", last.Episode)
	}
	v["air_date"] = first.Extra["air_date"]
	v["absolute"] = first.Extra["absolute"]
	if len(eps) == 1 {
		v["episode_title"] = safe(first.Title)
	}
	code := fmt.Sprintf("S%02dE%02d", first.Season, first.Episode)
	switch series.Extra["series_type"] {
	case "daily":
		if d := first.Extra["air_date"]; d != "" {
			code = d
		}
	case "anime":
		if len(eps) > 1 {
			code += fmt.Sprintf("-E%02d", last.Episode)
		}
		if abs, err := strconv.Atoi(first.Extra["absolute"]); err == nil {
			code += fmt.Sprintf(" - %03d", abs)
		}
	default:
		if len(eps) > 1 {
			code += fmt.Sprintf("-E%02d", last.Episode)
		}
	}
	v["episode_code"] = code
}

// Parse reads the values of the variables back from a path inside the root folder (without
// the file's extension), when it follows the pattern.
func (s Spec) Parse(p, rel string) (Values, bool) {
	segs := strings.Split(s.Pattern(p), "/")
	parts := strings.Split(strings.Trim(strings.ReplaceAll(rel, `\`, "/"), "/"), "/")
	if s.FileNamed {
		if len(parts) != len(segs) {
			return nil, false
		}
	} else if len(parts) <= len(segs) {
		return nil, false // the album's or game's files are inside its folder
	}
	out := Values{}
	for i, seg := range segs {
		var re strings.Builder
		re.WriteString("^")
		var names []string
		for _, t := range tokens(seg) {
			if t.name == "" {
				re.WriteString(regexp.QuoteMeta(t.text))
				continue
			}
			v, _ := s.variable(t.name)
			if v.Number {
				re.WriteString(`(\d+)`)
			} else {
				re.WriteString(`(.+?)`)
			}
			names = append(names, t.name)
		}
		re.WriteString("$")
		m := regexp.MustCompile(re.String()).FindStringSubmatch(parts[i])
		if m == nil {
			return nil, false
		}
		for j, n := range names {
			if prev, ok := out[n]; ok && prev != m[j+1] {
				return nil, false
			}
			out[n] = m[j+1]
		}
	}
	return out, true
}

// Source gives a kind's pattern as the administrator set it ("" = the default). Media
// handlers carry one; nil is the default.
type Source func(core.MediaKind) string

// Of returns the pattern of k from src.
func (src Source) Of(k core.MediaKind) string {
	if src == nil {
		return ""
	}
	return src(k)
}

// Match reads a library file by a pattern the administrator chose (never by the default: the
// kind's own parser knows those names and more). parsePath is the kind's parser, which still
// reads what the pattern does not say (season and episode, quality). folder is the item's
// folder and key tells items apart when several share it ("2021/" holding every movie of 2021).
func (s Spec) Match(p, rel string, parsePath func(string) (core.Parsed, bool)) (parsed core.Parsed, folder, key string, ok bool) {
	p = Clean(p)
	if p == "" || p == s.Default {
		return parsed, "", "", false
	}
	rel = filepath.ToSlash(rel)
	noExt := rel
	if s.FileNamed {
		noExt = strings.TrimSuffix(rel, filepath.Ext(rel))
	}
	v, ok := s.Parse(p, noExt)
	if !ok {
		return parsed, "", "", false
	}
	parsed, _ = parsePath(rel)
	parsed.Kind = s.Kind
	set := func(dst *string, names ...string) {
		for _, n := range names {
			if v[n] != "" {
				*dst = v[n]
				return
			}
		}
	}
	set(&parsed.Title, "title", "album", "original_title")
	set(&parsed.Author, "author")
	set(&parsed.Artist, "artist")
	if y, err := strconv.Atoi(v["year"]); err == nil {
		parsed.Year = y
	}
	if n, err := strconv.Atoi(v["season"]); err == nil {
		parsed.Season = n
	}
	if pl, ok := platform.ByName(v["platform"]); ok {
		parsed.Platform = pl.Slug
	}
	if parsed.Title == "" {
		return parsed, "", "", false
	}
	item, _ := s.split(p)
	parts := strings.Split(rel, "/")
	folder = strings.Join(parts[:min(len(item), len(parts)-1)], "/")
	key = strings.ToLower(folder + "\x00" + parsed.Title + "\x00" + strconv.Itoa(parsed.Year) + "\x00" + parsed.Author + parsed.Artist)
	return parsed, folder, key, true
}
