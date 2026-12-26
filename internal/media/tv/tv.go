// Package tv is the TV media kind plugin. A series is a top-level entity; its episodes are
// children with season and episode numbers (plus air date and absolute number). Series types:
// standard (SxxEyy), daily (air date) and anime (absolute numbers).
package tv

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/naming"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Handler implements core.MediaHandler for TV.
type Handler struct {
	// Naming gives the folder and file name pattern (nil: the default).
	Naming naming.Source
}

func (h Handler) spec() (naming.Spec, string) {
	s, _ := naming.For(core.KindTV)
	return s, h.Naming.Of(core.KindTV)
}

// FolderDepth is how many folders the pattern gives a series.
func (h Handler) FolderDepth() int { s, p := h.spec(); return s.FolderDepth(p) }

var _ core.MediaHandler = Handler{}
var _ core.PathParser = Handler{}

func (Handler) Kind() core.MediaKind { return core.KindTV }

func (Handler) Parse(title string) (core.Parsed, bool) { return parse.TV(title) }

func (Handler) Scale() []string { return quality.VideoScale }

func seriesOf(e core.Entity, parent *core.Entity) core.Entity {
	if parent != nil {
		return *parent
	}
	return e
}

// Titles are the titles of the series.
func (Handler) Titles(e core.Entity, parent *core.Entity) []string {
	return media.AltTitles(seriesOf(e, parent))
}

func seriesType(s core.Entity) string {
	if t := s.Extra["series_type"]; t != "" {
		return t
	}
	return "standard"
}

// Match decides whether a parsed release contains the episode target.
func (h Handler) Match(ep core.Entity, parent *core.Entity, p core.Parsed) bool {
	if p.Kind != core.KindTV {
		return false
	}
	series := seriesOf(ep, parent)
	if !slices.Contains(h.Titles(ep, parent), textnorm.Title(p.Title)) {
		return false
	}
	if p.Year > 0 && series.Year > 0 && !media.YearClose(p.Year, series.Year) {
		return false
	}
	if parent == nil { // the series itself: any release of it
		return true
	}
	return Covers(seriesType(series), ep, p)
}

// Covers reports whether a parsed release contains an episode.
func Covers(seriesType string, ep core.Entity, p core.Parsed) bool {
	switch {
	case p.AirDate != "":
		return ep.Extra["air_date"] == p.AirDate
	case p.Absolute > 0 && p.Season == 0:
		return ep.Extra["absolute"] == strconv.Itoa(p.Absolute)
	case p.FullSeason:
		return p.Season == ep.Season
	default:
		return p.Season == ep.Season && slices.Contains(p.Episodes, ep.Episode)
	}
}

// Query searches the episode (season and episode), or the whole series.
func (Handler) Query(ep core.Entity, parent *core.Entity) core.Query {
	series := seriesOf(ep, parent)
	q := core.Query{Kind: core.KindTV, Text: series.Title, IDs: series.IDs}
	if parent != nil {
		q.Season, q.Episode = ep.Season, ep.Episode
	}
	return q
}

// Folder is the series' folder by the pattern; by default "Show Name (2019) {tvdb-123}".
func (h Handler) Folder(e core.Entity) string {
	s, p := h.spec()
	return s.Folder(p, s.Values(e, nil, ""))
}

func (Handler) MediaFile(name string, size int64) bool { return media.IsVideo(name, size) }

// EpisodeFileName renders the default name of a file holding eps:
// "Show - S01E02 - Title [Quality]" (multi-episode "S01E01-E02", daily "Show - 2024-01-15 -
// Title", anime adds the absolute number).
func EpisodeFileName(series core.Entity, eps []core.Entity, q string) string {
	s, _ := naming.For(core.KindTV)
	return pathBase(s.Inside("", s.Values(series, eps, q)))
}

func pathBase(p string) string { return p[strings.LastIndex(p, "/")+1:] }

// Plan places every video file of the download on the episodes it contains. The grabbed
// episode must be among them.
func (h Handler) Plan(target core.Entity, parent *core.Entity, siblings []core.Entity, files []string, q string) ([]core.Placement, error) {
	if parent == nil {
		return nil, errors.New("downloads are imported per episode")
	}
	series := *parent
	folder := series.Path
	if folder == "" {
		folder = h.Folder(series)
	}
	pool := append([]core.Entity{}, siblings...)
	if !slices.ContainsFunc(pool, func(e core.Entity) bool { return e.ID == target.ID }) {
		pool = append(pool, target)
	}
	var out []core.Placement
	used := map[int64]bool{}
	for _, f := range files {
		p, ok := parse.TVPath(f) // "Show.S02/E05.mkv": the folder names the season
		if !ok {
			// A single file named after nothing: it is the grabbed episode.
			if len(files) == 1 {
				p = core.Parsed{Kind: core.KindTV, Season: target.Season, Episodes: []int{target.Episode}}
			} else {
				continue
			}
		}
		if p.FullSeason {
			continue // a file must name its episodes
		}
		var eps []core.Entity
		for _, ep := range pool {
			if Covers(seriesType(series), ep, p) && !used[ep.ID] {
				eps = append(eps, ep)
			}
		}
		if len(eps) == 0 {
			continue
		}
		slices.SortFunc(eps, func(a, b core.Entity) int { return a.Episode - b.Episode })
		for _, ep := range eps {
			used[ep.ID] = true
		}
		quality := q
		if fq := parse.VideoQuality(parse.Clean(filepath.Base(f))); fq != "" {
			quality = fq
		}
		spec, pat := h.spec()
		rel := filepath.Join(folder, spec.Inside(pat, spec.Values(series, eps, quality))+strings.ToLower(filepath.Ext(f)))
		// Multi-episode files get one placement per episode with the same destination:
		// the first records the file, the others link to it.
		for _, ep := range eps {
			out = append(out, core.Placement{Src: f, EntityID: ep.ID, Rel: rel, Quality: quality})
		}
	}
	if !slices.ContainsFunc(out, func(pl core.Placement) bool { return pl.EntityID == target.ID }) {
		return nil, fmt.Errorf("the download does not contain S%02dE%02d", target.Season, target.Episode)
	}
	return out, nil
}

// ParsePath reads "Show (2019)/Season 01/Show - S01E02 - Title [WEBDL-1080p].mkv".
func (h Handler) ParsePath(rel string) (core.Parsed, bool) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 2 {
		return parse.TV(parts[0])
	}
	file := parts[len(parts)-1]
	p, ok := parse.TVPath(rel) // "Show/Season 2/05 - Title.mkv"
	if !ok {
		return p, false
	}
	folder := parts[0]
	if fp, ok := parse.Movie(folder); ok { // "Show (2019) {tvdb-1}" → title and year
		p.Title, p.Year = fp.Title, fp.Year
	} else {
		p.Title = parse.Clean(folder)
	}
	if q := parse.VideoQuality(parse.Clean(file)); q != "" {
		p.Quality = q
	}
	return p, true
}

// MatchPath reads a library file by the pattern, when it is not the default.
func (h Handler) MatchPath(rel string) (core.Parsed, string, string, bool) {
	s, p := h.spec()
	return s.Match(p, rel, h.ParsePath)
}
