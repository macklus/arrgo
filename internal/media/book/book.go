// Package book is the book media kind plugin: a book is a top-level entity with its author in
// Extra["author"]; the best format of a download is imported.
package book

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

// Handler implements core.MediaHandler for books.
type Handler struct {
	// Naming gives the folder and file name pattern (nil: the default).
	Naming naming.Source
}

func (h Handler) spec() (naming.Spec, string) {
	s, _ := naming.For(core.KindBook)
	return s, h.Naming.Of(core.KindBook)
}

var (
	_ core.MediaHandler  = Handler{}
	_ core.PathParser    = Handler{}
	_ core.FolderDepther = Handler{}
)

func (Handler) Kind() core.MediaKind                          { return core.KindBook }
func (Handler) Parse(t string) (core.Parsed, bool)            { return parse.Book(t) }
func (Handler) Scale() []string                               { return quality.BookScale }
func (Handler) Titles(e core.Entity, _ *core.Entity) []string { return media.AltTitles(e) }

// Match: same title and author, year within one when both are known.
func (h Handler) Match(e core.Entity, _ *core.Entity, p core.Parsed) bool {
	if p.Kind != core.KindBook {
		return false
	}
	if !slices.Contains(h.Titles(e, nil), textnorm.Title(p.Title)) || !media.YearClose(e.Year, p.Year) {
		return false
	}
	return e.Extra["author"] == "" || p.Author == "" || media.SameName(e.Extra["author"], p.Author)
}

func (Handler) Query(e core.Entity, _ *core.Entity) core.Query {
	return core.Query{Kind: core.KindBook, Text: strings.TrimSpace(e.Extra["author"] + " " + e.Title), Year: e.Year, IDs: e.IDs}
}

// FolderDepth is how many folders the pattern gives a book.
func (h Handler) FolderDepth() int { s, p := h.spec(); return s.FolderDepth(p) }

// Folder is the book's folder by the pattern; by default "Author/Title (Year)".
func (h Handler) Folder(e core.Entity) string {
	s, p := h.spec()
	return s.Folder(p, s.Values(e, nil, ""))
}

func (Handler) MediaFile(name string, _ int64) bool {
	return media.BookExt[strings.ToLower(filepath.Ext(name))]
}

func format(f string) string { return strings.TrimPrefix(strings.ToLower(filepath.Ext(f)), ".") }

// Plan imports the best format of the download, named by the pattern
// ("Author/Title (Year)/Title.ext" by default).
func (h Handler) Plan(e core.Entity, _ *core.Entity, _ []core.Entity, files []string, _ string) ([]core.Placement, error) {
	best, rank := "", -1
	for _, f := range files {
		if r := slices.Index(quality.BookScale, format(f)); h.MediaFile(f, 0) && r > rank {
			best, rank = f, r
		}
	}
	if best == "" {
		return nil, errors.New("no book file in the download")
	}
	folder := e.Path
	if folder == "" {
		folder = h.Folder(e)
	}
	s, p := h.spec()
	name := s.Inside(p, s.Values(e, nil, format(best))) + "." + format(best)
	return []core.Placement{{Src: best, EntityID: e.ID, Rel: filepath.Join(folder, name), Quality: format(best)}}, nil
}

// ParsePath reads "Author/Title (Year)/Title.epub".
func (h Handler) ParsePath(rel string) (core.Parsed, bool) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 3 {
		return parse.Book(parts[len(parts)-1])
	}
	p := core.Parsed{Kind: core.KindBook, Author: parts[0], Quality: format(rel)}
	if mp, ok := parse.Movie(parts[1]); ok && mp.Year > 0 {
		p.Title, p.Year = mp.Title, mp.Year
	} else {
		p.Title = strings.TrimSpace(parts[1])
	}
	return p, p.Title != ""
}

// MatchPath reads a library file by the pattern, when it is not the default.
func (h Handler) MatchPath(rel string) (core.Parsed, string, string, bool) {
	s, p := h.spec()
	return s.Match(p, rel, h.ParsePath)
}
