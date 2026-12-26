// Package music is the music media kind plugin: an album is a top-level entity with its
// artist in Extra["artist"]; its tracks are imported as files of the album.
package music

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/naming"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Handler implements core.MediaHandler for albums.
type Handler struct {
	// Naming gives the folder pattern (nil: the default).
	Naming naming.Source
}

var (
	_ core.MediaHandler  = Handler{}
	_ core.PathParser    = Handler{}
	_ core.FolderDepther = Handler{}
)

func (Handler) Kind() core.MediaKind                          { return core.KindMusic }
func (Handler) Parse(t string) (core.Parsed, bool)            { return parse.Music(t) }
func (Handler) Scale() []string                               { return quality.MusicScale }
func (Handler) Titles(e core.Entity, _ *core.Entity) []string { return media.AltTitles(e) }

// Match: same album title and artist, year within one.
func (h Handler) Match(e core.Entity, _ *core.Entity, p core.Parsed) bool {
	if p.Kind != core.KindMusic {
		return false
	}
	if !slices.Contains(h.Titles(e, nil), textnorm.Title(p.Title)) || !media.YearClose(e.Year, p.Year) {
		return false
	}
	return e.Extra["artist"] == "" || p.Artist == "" || media.SameName(e.Extra["artist"], p.Artist)
}

func (Handler) Query(e core.Entity, _ *core.Entity) core.Query {
	return core.Query{Kind: core.KindMusic, Text: strings.TrimSpace(e.Extra["artist"] + " " + e.Title), Year: e.Year, IDs: e.IDs}
}

// Folder is the album's folder by the pattern; by default "Artist/Album (Year)".
func (h Handler) Folder(e core.Entity) string {
	s, _ := naming.For(core.KindMusic)
	return s.Folder(h.Naming.Of(core.KindMusic), s.Values(e, nil, ""))
}

// FolderDepth is how many folders the pattern gives an album.
func (h Handler) FolderDepth() int {
	s, _ := naming.For(core.KindMusic)
	return s.FolderDepth(h.Naming.Of(core.KindMusic))
}

func (Handler) MediaFile(name string, _ int64) bool {
	return media.AudioExt[strings.ToLower(filepath.Ext(name))]
}

var reDisc = regexp.MustCompile(`(?i)^(cd|disc|disk)\s*(\d+)$`)

// Plan imports every audio file into the album folder, keeping the track file names
// (multi-disc folders become a "Disc N - " prefix).
func (h Handler) Plan(e core.Entity, _ *core.Entity, _ []core.Entity, files []string, q string) ([]core.Placement, error) {
	folder := e.Path
	if folder == "" {
		folder = h.Folder(e)
	}
	var out []core.Placement
	for _, f := range files {
		if !h.MediaFile(f, 0) {
			continue
		}
		name := filepath.Base(f)
		if m := reDisc.FindStringSubmatch(filepath.Base(filepath.Dir(f))); m != nil {
			name = "Disc " + m[2] + " - " + name
		}
		fq := q
		if fq == "" {
			fq = fileQuality(f)
		}
		out = append(out, core.Placement{Src: f, EntityID: e.ID, Rel: filepath.Join(folder, media.SafeName(name)), Quality: fq})
	}
	if len(out) == 0 {
		return nil, errors.New("no audio files in the download")
	}
	return out, nil
}

func fileQuality(f string) string {
	switch strings.ToLower(filepath.Ext(f)) {
	case ".flac", ".alac", ".wav":
		return "FLAC"
	case ".mp3":
		return "MP3-320"
	}
	return ""
}

// ParsePath reads "Artist/Album (Year)/01 - Track.flac".
func (h Handler) ParsePath(rel string) (core.Parsed, bool) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 3 {
		return core.Parsed{}, false
	}
	p := core.Parsed{Kind: core.KindMusic, Artist: parts[0]}
	album := parts[1]
	if mp, ok := parse.Movie(album); ok && mp.Year > 0 { // "Album (1997)" → title and year
		p.Title, p.Year = mp.Title, mp.Year
	} else {
		p.Title = strings.TrimSpace(album)
	}
	p.Quality = parse.MusicQuality(album)
	if p.Quality == "" {
		p.Quality = fileQuality(rel)
	}
	return p, p.Title != ""
}

// MatchPath reads a library file by the pattern, when it is not the default.
func (h Handler) MatchPath(rel string) (core.Parsed, string, string, bool) {
	s, _ := naming.For(core.KindMusic)
	return s.Match(h.Naming.Of(core.KindMusic), rel, h.ParsePath)
}
