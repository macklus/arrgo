// Package media holds what the media kind plugins share: naming helpers and the registry.
package media

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
)

// Registry maps each kind to its handler. It is built in internal/app.
type Registry map[core.MediaKind]core.MediaHandler

// Get returns the handler of a kind or an error.
func (r Registry) Get(k core.MediaKind) (core.MediaHandler, error) {
	h, ok := r[k]
	if !ok {
		return nil, fmt.Errorf("no handler for media kind %q", k)
	}
	return h, nil
}

var reUnsafe = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

// SafeName removes characters that are invalid in file names on common filesystems.
func SafeName(s string) string {
	s = strings.ReplaceAll(s, ": ", " - ")
	s = reUnsafe.ReplaceAllString(s, "")
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimRight(strings.TrimSpace(s), ".")
}

// IDTag renders the provider id tag used in folder names: "{tmdb-438631}".
func IDTag(ids map[string]string, providers ...string) string {
	for _, p := range providers {
		if v := ids[p]; v != "" {
			return "{" + p + "-" + v + "}"
		}
	}
	return ""
}

var reIDTag = regexp.MustCompile(`\{(tmdb|tvdb|imdb|mbid|olid|isbn)-([A-Za-z0-9-]+)\}`)

// ParseIDTag extracts a provider id from a folder name: "Dune (2021) {tmdb-438631}" → tmdb, 438631.
func ParseIDTag(name string) (provider, id string, ok bool) {
	m := reIDTag.FindStringSubmatch(name)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// AltTitles returns the normalised title plus the alternative titles stored in Extra["alt_titles"]
// (separated by "|") and Extra["original_title"].
func AltTitles(e core.Entity) []string {
	seen := map[string]bool{}
	var out []string
	add := func(t string) {
		n := textnorm.Title(t)
		if n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	add(e.Title)
	add(e.Extra["original_title"])
	add(e.Extra["local_title"]) // releases named in the library language match too
	for _, t := range strings.Split(e.Extra["alt_titles"], "|") {
		add(t)
	}
	return out
}

// NameTitle is the title folders and files are named after: the library-language title
// when the item is forced to it (Extra["name_title"]), the provider title otherwise.
func NameTitle(e core.Entity) string {
	if t := strings.TrimSpace(e.Extra["name_title"]); t != "" {
		return t
	}
	return e.Title
}

// Video and audio extensions.
var (
	VideoExt = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".ts": true, ".wmv": true, ".mov": true, ".webm": true}
	AudioExt = map[string]bool{".flac": true, ".mp3": true, ".m4a": true, ".ogg": true, ".opus": true, ".wav": true, ".aac": true, ".alac": true, ".m4b": true}
	BookExt  = map[string]bool{".epub": true, ".mobi": true, ".azw3": true, ".pdf": true}
)

// SampleLimit: video files named "sample" below this size are skipped.
const SampleLimit = 200 << 20

// IsVideo reports a video file that is not a sample.
func IsVideo(name string, size int64) bool {
	if !VideoExt[strings.ToLower(filepath.Ext(name))] {
		return false
	}
	base := strings.ToLower(filepath.Base(name))
	if strings.Contains(base, "sample") && size < SampleLimit {
		return false
	}
	return true
}

// Largest returns the biggest file of a list ("" when empty).
func Largest(files []string) string {
	best, size := "", int64(-1)
	for _, f := range files {
		if fi, err := os.Stat(f); err == nil && fi.Size() > size {
			best, size = f, fi.Size()
		}
	}
	return best
}

// YearClose reports whether two years match, allowing a difference of one
// (release dates differ between countries). Zero means unknown.
func YearClose(a, b int) bool {
	if a == 0 || b == 0 {
		return true
	}
	d := a - b
	return d >= -1 && d <= 1
}

// TopFolder returns the first depth components of a relative path.
func TopFolder(rel string, depth int) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if depth < 1 {
		depth = 1
	}
	if len(parts) <= depth {
		depth = len(parts) - 1
		if depth < 1 {
			depth = 1
		}
	}
	return strings.Join(parts[:depth], "/")
}

// SameName compares two names normalised (artists, authors).
func SameName(a, b string) bool {
	na, nb := textnorm.Title(a), textnorm.Title(b)
	return na != "" && (na == nb || strings.HasPrefix(na, nb+" ") || strings.HasPrefix(nb, na+" "))
}

// Identifies reports whether a metadata result is the title a parsed name speaks of: one of
// its titles (original, local and alternative ones too), a year within one when both are
// known, and the same artist or author when both are known.
func Identifies(r core.Entity, p core.Parsed) bool {
	if !YearClose(r.Year, p.Year) || !slices.Contains(AltTitles(r), textnorm.Title(p.Title)) {
		return false
	}
	for _, k := range []struct{ have, want string }{{r.Extra["artist"], p.Artist}, {r.Extra["author"], p.Author}} {
		if k.have != "" && k.want != "" && !SameName(k.have, k.want) {
			return false
		}
	}
	return true
}

// Identify returns the first result that Identifies the parsed name.
func Identify(results []core.Entity, p core.Parsed) (core.Entity, bool) {
	for _, r := range results {
		if Identifies(r, p) {
			return r, true
		}
	}
	return core.Entity{}, false
}

// extraFolders and extraSuffixes are the Plex/Jellyfin names of a movie's or series' extras.
var (
	extraFolders = map[string]bool{"extras": true, "featurettes": true, "behind the scenes": true, "deleted scenes": true,
		"interviews": true, "scenes": true, "shorts": true, "trailers": true, "other": true, "clips": true}
	extraSuffixes = []string{"-trailer", "-featurette", "-behindthescenes", "-deleted", "-deletedscene", "-interview",
		"-scene", "-short", "-other", "-extra", "-clip"}
)

// IsExtra reports a trailer, featurette or other extra by its folder or name suffix (Plex's
// conventions), or a sample: a file that is not the movie or episode itself.
func IsExtra(rel string) bool {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for _, d := range parts[:len(parts)-1] {
		if extraFolders[strings.ToLower(d)] {
			return true
		}
	}
	base := strings.ToLower(strings.TrimSuffix(parts[len(parts)-1], filepath.Ext(rel)))
	for _, s := range extraSuffixes {
		if strings.HasSuffix(base, s) {
			return true
		}
	}
	return base == "sample" || strings.HasSuffix(base, "-sample") || strings.HasSuffix(base, ".sample")
}
