// Package movie is the movie media kind plugin.
package movie

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/naming"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Handler implements core.MediaHandler for movies.
type Handler struct {
	// Naming gives the folder and file name pattern (nil: the default).
	Naming naming.Source
}

func (h Handler) spec() (naming.Spec, string) {
	s, _ := naming.For(core.KindMovie)
	return s, h.Naming.Of(core.KindMovie)
}

// FolderDepth is how many folders the pattern gives a movie.
func (h Handler) FolderDepth() int { s, p := h.spec(); return s.FolderDepth(p) }

var _ core.MediaHandler = Handler{}

func (Handler) Kind() core.MediaKind { return core.KindMovie }

func (Handler) Parse(title string) (core.Parsed, bool) { return parse.Movie(title) }

func (Handler) Scale() []string { return quality.VideoScale }

func (Handler) Titles(e core.Entity, _ *core.Entity) []string { return media.AltTitles(e) }

// Match: same normalised title (or an alternative one) and a year within one.
func (h Handler) Match(e core.Entity, _ *core.Entity, p core.Parsed) bool {
	if p.Kind != core.KindMovie && p.Kind != "" {
		return false
	}
	return slices.Contains(h.Titles(e, nil), textnorm.Title(p.Title)) && media.YearClose(e.Year, p.Year)
}

func (Handler) Query(e core.Entity, _ *core.Entity) core.Query {
	return core.Query{Kind: core.KindMovie, Text: e.Title, Year: e.Year, IDs: e.IDs}
}

// Folder is the movie's folder by the pattern; by default "Dune (2021) {tmdb-438631}".
func (h Handler) Folder(e core.Entity) string {
	s, p := h.spec()
	return s.Folder(p, s.Values(e, nil, ""))
}

func (Handler) MediaFile(name string, size int64) bool { return media.IsVideo(name, size) }

// Plan imports the largest video file into the movie's folder, named by the pattern
// ("<Title> (<Year>) [<Quality>].<ext>" by default).
func (h Handler) Plan(e core.Entity, _ *core.Entity, _ []core.Entity, files []string, q string) ([]core.Placement, error) {
	src := media.Largest(files)
	if src == "" {
		return nil, errors.New("no video file in the download")
	}
	folder := e.Path
	if folder == "" {
		folder = h.Folder(e)
	}
	s, p := h.spec()
	name := s.Inside(p, s.Values(e, nil, q))
	ext := strings.ToLower(filepath.Ext(src))
	return []core.Placement{{Src: src, EntityID: e.ID, Rel: filepath.Join(folder, name+ext), Quality: q}}, nil
}

// ParsePath reads "Dune (2021) {tmdb-438631}/Dune (2021) [WEBDL-1080p].mkv": title and year
// from the folder (or the file when it sits in the root), quality from the file name.
func (h Handler) ParsePath(rel string) (core.Parsed, bool) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	file := parts[len(parts)-1]
	name := strings.TrimSuffix(file, filepath.Ext(file))
	folder := name
	if len(parts) > 1 {
		folder = parts[0]
	}
	p, ok := parse.Movie(folder)
	if !ok {
		// "Title (Year)" folders without tags still parse; plain titles too.
		if p, ok = parse.Movie(name); !ok {
			return p, false
		}
	}
	q := parse.VideoQuality(parse.Clean(file))
	if q == "" {
		q = parse.VideoQuality(parse.Clean(folder))
	}
	p.Quality = q
	return p, true
}

// MatchPath reads a library file by the pattern, when it is not the default.
func (h Handler) MatchPath(rel string) (core.Parsed, string, string, bool) {
	s, p := h.spec()
	return s.Match(p, rel, h.ParsePath)
}
