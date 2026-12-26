// Package game is the games media kind plugin: a game is a top-level entity for one platform
// (Extra["platform"], a slug of internal/media/platform), kept as "Platform/Title (Year)" with the
// download's files and folders inside, as the release had them (installers, disc images,
// ROMs).
package game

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
	"github.com/macklus/arrgo/internal/media/platform"
	"github.com/macklus/arrgo/internal/search/quality"
)

// Handler implements core.MediaHandler for games. Verify, when set, reports whether the
// files of a download match a known No-Intro / Redump dump of the platform: the import is
// then marked Verified.
type Handler struct {
	// Naming gives the folder pattern (nil: the default).
	Naming naming.Source
	Verify func(platform string, files []string) bool
}

var (
	_ core.MediaHandler  = Handler{}
	_ core.PathParser    = Handler{}
	_ core.FolderDepther = Handler{}
	_ core.ArchiveKeeper = Handler{}
)

// KeepArchive: disc images and single-file archives are the game itself (a .zip or .7z
// ROM, an .iso); multi-volume and .rar scene archives are unpacked.
func (Handler) KeepArchive(name string) bool {
	n := strings.ToLower(name)
	for _, s := range []string{".iso", ".zip", ".7z"} {
		if strings.HasSuffix(n, s) {
			return true
		}
	}
	return false
}

func (Handler) Kind() core.MediaKind                          { return core.KindGame }
func (Handler) Parse(t string) (core.Parsed, bool)            { return parse.Game(t) }
func (Handler) Scale() []string                               { return quality.GameScale }
func (Handler) Titles(e core.Entity, _ *core.Entity) []string { return media.AltTitles(e) }

// Match: same title, the same platform when both are known, year within one when both are.
func (h Handler) Match(e core.Entity, _ *core.Entity, p core.Parsed) bool {
	if p.Kind != core.KindGame {
		return false
	}
	if !slices.Contains(h.Titles(e, nil), textnorm.Title(p.Title)) || !media.YearClose(e.Year, p.Year) {
		return false
	}
	pl := e.Extra["platform"]
	return pl == "" || p.Platform == "" || pl == p.Platform
}

func (Handler) Query(e core.Entity, _ *core.Entity) core.Query {
	return core.Query{Kind: core.KindGame, Text: e.Title, Year: e.Year, IDs: e.IDs, Platform: e.Extra["platform"]}
}

// Folder is the game's folder by the pattern; by default "Platform/Title (Year)"
// ("Other platforms" when the platform is unknown).
func (h Handler) Folder(e core.Entity) string {
	s, _ := naming.For(core.KindGame)
	return s.Folder(h.Naming.Of(core.KindGame), s.Values(e, nil, ""))
}

// FolderDepth is how many folders the pattern gives a game.
func (h Handler) FolderDepth() int {
	s, _ := naming.For(core.KindGame)
	return s.FolderDepth(h.Naming.Of(core.KindGame))
}

func (Handler) MediaFile(name string, _ int64) bool { return platform.GameFile(name) }

// Plan imports every game file of the download into the game's folder, keeping the
// download's own folders (installers need them). The quality is the release's, or Verified
// when Verify recognises the dump.
func (h Handler) Plan(e core.Entity, _ *core.Entity, _ []core.Entity, files []string, q string) ([]core.Placement, error) {
	var keep []string
	for _, f := range files {
		if h.MediaFile(f, 0) {
			keep = append(keep, f)
		}
	}
	if len(keep) == 0 {
		return nil, errors.New("no game files in the download")
	}
	folder := e.Path
	if folder == "" {
		folder = h.Folder(e)
	}
	if q == "" {
		q = fileQuality(keep)
	}
	if h.Verify != nil && h.Verify(e.Extra["platform"], keep) {
		q = parse.GameVerified
	}
	root := commonDir(keep)
	out := make([]core.Placement, 0, len(keep))
	for _, f := range keep {
		rel, err := filepath.Rel(root, f)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = filepath.Base(f)
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")
		for i := range parts {
			parts[i] = media.SafeName(parts[i])
		}
		out = append(out, core.Placement{Src: f, EntityID: e.ID, Rel: filepath.Join(append([]string{folder}, parts...)...), Quality: q})
	}
	return out, nil
}

// fileQuality guesses the quality of files without a release name: disc and cartridge
// images are Image; anything else is unknown ("").
func fileQuality(files []string) string {
	for _, f := range files {
		if _, ok := platform.ByExt(f); ok || platform.ImageExts[strings.ToLower(filepath.Ext(f))] {
			return parse.GameImage
		}
	}
	return ""
}

// commonDir is the deepest folder holding every file.
func commonDir(files []string) string {
	dir := filepath.Dir(files[0])
	for _, f := range files[1:] {
		for !strings.HasPrefix(filepath.Dir(f)+string(filepath.Separator), dir+string(filepath.Separator)) {
			parent := filepath.Dir(dir)
			if parent == dir {
				return dir
			}
			dir = parent
		}
	}
	return dir
}

// ParsePath reads "Platform/Title (Year)/…": the platform from the first folder, the title
// and year from the second, the quality from the files.
func (h Handler) ParsePath(rel string) (core.Parsed, bool) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 3 {
		return parse.Game(parts[len(parts)-1])
	}
	p := core.Parsed{Kind: core.KindGame, Quality: fileQuality([]string{rel})}
	if pl, ok := platform.ByName(parts[0]); ok {
		p.Platform = pl.Slug
	}
	if mp, ok := parse.Movie(parts[1]); ok && mp.Year > 0 { // "Title (2017)"
		p.Title, p.Year = mp.Title, mp.Year
	} else {
		p.Title = strings.TrimSpace(parts[1])
	}
	return p, p.Title != ""
}

// MatchPath reads a library file by the pattern, when it is not the default.
func (h Handler) MatchPath(rel string) (core.Parsed, string, string, bool) {
	s, _ := naming.For(core.KindGame)
	return s.Match(h.Naming.Of(core.KindGame), rel, h.ParsePath)
}
