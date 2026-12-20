// Package movie is the movie media kind plugin.
package movie

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Handler implements core.MediaHandler for movies.
type Handler struct{}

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

// Folder: "Dune (2021) {tmdb-438631}".
func (Handler) Folder(e core.Entity) string {
	name := media.SafeName(media.NameTitle(e))
	if e.Year > 0 {
		name += fmt.Sprintf(" (%d)", e.Year)
	}
	if tag := media.IDTag(e.IDs, "tmdb", "imdb"); tag != "" {
		name += " " + tag
	}
	return name
}

func (Handler) MediaFile(name string, size int64) bool { return media.IsVideo(name, size) }

// Plan imports the largest video file as "<folder>/<Title> (<Year>) [<Quality>].<ext>".
func (h Handler) Plan(e core.Entity, _ *core.Entity, _ []core.Entity, files []string, q string) ([]core.Placement, error) {
	src := media.Largest(files)
	if src == "" {
		return nil, errors.New("no video file in the download")
	}
	folder := e.Path
	if folder == "" {
		folder = h.Folder(e)
	}
	name := media.SafeName(media.NameTitle(e))
	if e.Year > 0 {
		name += fmt.Sprintf(" (%d)", e.Year)
	}
	if q != "" {
		name += " [" + q + "]"
	}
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
