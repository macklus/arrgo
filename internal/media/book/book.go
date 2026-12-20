// Package book is the book media kind plugin: a book is a top-level entity with its author in
// Extra["author"]; the best format of a download is imported.
package book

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

// Handler implements core.MediaHandler for books.
type Handler struct{}

var (
	_ core.MediaHandler  = Handler{}
	_ core.PathParser    = Handler{}
	_ core.FolderDepther = Handler{}
)

func (Handler) Kind() core.MediaKind                          { return core.KindBook }
func (Handler) Parse(t string) (core.Parsed, bool)            { return parse.Book(t) }
func (Handler) Scale() []string                               { return quality.BookScale }
func (Handler) FolderDepth() int                              { return 2 }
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

// Folder: "Author/Title (Year)".
func (Handler) Folder(e core.Entity) string {
	author := media.SafeName(e.Extra["author"])
	if author == "" {
		author = "Unknown Author"
	}
	title := media.SafeName(e.Title)
	if e.Year > 0 {
		title += fmt.Sprintf(" (%d)", e.Year)
	}
	return author + "/" + title
}

func (Handler) MediaFile(name string, _ int64) bool {
	return media.BookExt[strings.ToLower(filepath.Ext(name))]
}

func format(f string) string { return strings.TrimPrefix(strings.ToLower(filepath.Ext(f)), ".") }

// Plan imports the best format of the download as "Author/Title (Year)/Title.ext".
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
	name := media.SafeName(e.Title) + "." + format(best)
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
