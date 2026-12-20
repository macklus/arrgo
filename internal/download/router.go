// Package download picks the Downloader from the SourceRef scheme and holds what the
// clients share: reference schemes and remote path mapping.
package download

import (
	"fmt"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// Router chooses the first client that handles a reference.
type Router struct{ Clients []core.Downloader }

// For returns the client for ref.
func (r *Router) For(ref core.SourceRef) (core.Downloader, error) {
	for _, c := range r.Clients {
		if c.Handles(ref) {
			return c, nil
		}
	}
	return nil, fmt.Errorf("no download client accepts %q", Scheme(ref))
}

// ByName returns the client with that name.
func (r *Router) ByName(name string) (core.Downloader, error) {
	for _, c := range r.Clients {
		if c.Name() == name {
			return c, nil
		}
	}
	return nil, fmt.Errorf("download client %q is not configured", name)
}

// Reference schemes. Torrent and NZB links over HTTP carry a prefix so the router can
// tell them apart from plain HTTP downloads: "torrent+https://...", "nzb+https://...".
const (
	SchemeMagnet   = "magnet"
	SchemeTorrent  = "torrent"
	SchemeNZB      = "nzb"
	SchemeTelegram = "tg"
	SchemeHTTP     = "http"
	SchemeYTDL     = "ytdl" // "ytdl+https://...": a video page downloaded with yt-dlp
)

// Scheme classifies a reference.
func Scheme(ref core.SourceRef) string {
	s := string(ref)
	switch {
	case strings.HasPrefix(s, "magnet:"):
		return SchemeMagnet
	case strings.HasPrefix(s, "torrent+"):
		return SchemeTorrent
	case strings.HasPrefix(s, "nzb+"):
		return SchemeNZB
	case strings.HasPrefix(s, "tg://"):
		return SchemeTelegram
	case strings.HasPrefix(s, "ytdl+"):
		return SchemeYTDL
	case strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://"):
		return SchemeHTTP
	}
	return ""
}

// StripPrefix removes the "torrent+" / "nzb+" / "ytdl+" prefix.
func StripPrefix(ref core.SourceRef) string {
	s := string(ref)
	for _, p := range []string{"torrent+", "nzb+", "ytdl+"} {
		s = strings.TrimPrefix(s, p)
	}
	return s
}

// PathMap translates paths as a remote service sees them into arrgo paths.
type PathMap struct{ Remote, Local string }

// ToLocal maps a remote path to the local one (longest prefix wins).
func ToLocal(p string, maps []PathMap) string {
	best := -1
	for i, m := range maps {
		if m.Remote != "" && strings.HasPrefix(p, m.Remote) && (best < 0 || len(m.Remote) > len(maps[best].Remote)) {
			best = i
		}
	}
	if best < 0 {
		return p
	}
	return maps[best].Local + strings.TrimPrefix(p, maps[best].Remote)
}

// ParsePathMaps reads "remote=local" pairs separated by commas or new lines.
func ParsePathMaps(s string) []PathMap {
	var out []PathMap
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' }) {
		remote, local, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(remote) != "" {
			out = append(out, PathMap{Remote: strings.TrimSpace(remote), Local: strings.TrimSpace(local)})
		}
	}
	return out
}
