// Package mediaserver tells Plex, Jellyfin, Emby and Kodi to rescan, partially by path.
package mediaserver

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/macklus/arrgo/internal/kit/fetch"
)

// PathMap translates arrgo paths (/data/media/...) into media server paths.
type PathMap struct{ From, To string }

func mapPath(p string, maps []PathMap) string {
	for _, m := range maps {
		if m.From != "" && strings.HasPrefix(p, m.From) {
			return m.To + strings.TrimPrefix(p, m.From)
		}
	}
	return p
}

// ParsePathMaps reads "from=to" pairs separated by commas or new lines.
func ParsePathMaps(s string) []PathMap {
	var out []PathMap
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' }) {
		from, to, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.TrimSpace(from) != "" {
			out = append(out, PathMap{From: strings.TrimSpace(from), To: strings.TrimSpace(to)})
		}
	}
	return out
}

// Jellyfin uses POST /Library/Media/Updated (Emby too).
type Jellyfin struct {
	Label   string
	BaseURL string
	APIKey  string
	Maps    []PathMap
	Emby    bool // Emby authenticates with X-Emby-Token
	HTTP    *http.Client
}

// auth sets the credentials header. Recent Jellyfin versions only accept the
// Authorization header; the legacy X-MediaBrowser-Token is refused.
func (j *Jellyfin) auth(req *http.Request) {
	if j.Emby {
		req.Header.Set("X-Emby-Token", j.APIKey)
		return
	}
	req.Header.Set("Authorization", `MediaBrowser Client="arrgo", Token="`+j.APIKey+`"`)
}

func (j *Jellyfin) Name() string {
	if j.Label != "" {
		return j.Label
	}
	return "jellyfin"
}

// Test checks the URL and the API key.
func (j *Jellyfin) Test(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(j.BaseURL, "/")+"/System/Info", nil)
	if err != nil {
		return err
	}
	j.auth(req)
	return do(client(j.HTTP), req)
}

func (j *Jellyfin) Notify(ctx context.Context, paths []string) error {
	type upd struct {
		Path       string `json:"Path"`
		UpdateType string `json:"UpdateType"`
	}
	body := struct {
		Updates []upd `json:"Updates"`
	}{}
	for _, p := range paths {
		body.Updates = append(body.Updates, upd{Path: mapPath(p, j.Maps), UpdateType: "scan"})
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(j.BaseURL, "/")+"/Library/Media/Updated", bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	j.auth(req)
	return do(client(j.HTTP), req)
}

// Plex uses GET /library/sections/{id}/refresh?path=...; the section is found by path.
type Plex struct {
	Label   string
	BaseURL string
	Token   string
	Maps    []PathMap
	HTTP    *http.Client
}

func (p *Plex) Name() string {
	if p.Label != "" {
		return p.Label
	}
	return "plex"
}

// Test checks the URL and the token.
func (p *Plex) Test(ctx context.Context) error {
	_, err := p.sections(ctx)
	return err
}

type plexSection struct {
	Key       string `xml:"key,attr"`
	Locations []struct {
		Path string `xml:"path,attr"`
	} `xml:"Location"`
}

func (p *Plex) sections(ctx context.Context) ([]plexSection, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(p.BaseURL, "/")+"/library/sections", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Plex-Token", p.Token)
	resp, err := client(p.HTTP).Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("plex sections: HTTP %d", resp.StatusCode)
	}
	var mc struct {
		Dirs []plexSection `xml:"Directory"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&mc); err != nil {
		return nil, err
	}
	return mc.Dirs, nil
}

func (p *Plex) Notify(ctx context.Context, paths []string) error {
	secs, err := p.sections(ctx)
	if err != nil {
		return err
	}
	for _, raw := range paths {
		path := mapPath(raw, p.Maps)
		for _, s := range secs {
			for _, l := range s.Locations {
				if !strings.HasPrefix(path, l.Path) {
					continue
				}
				u := fmt.Sprintf("%s/library/sections/%s/refresh?path=%s",
					strings.TrimRight(p.BaseURL, "/"), s.Key, url.QueryEscape(path))
				req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
				if err != nil {
					return err
				}
				req.Header.Set("X-Plex-Token", p.Token)
				if err := do(client(p.HTTP), req); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return http.DefaultClient
}

func do(c *http.Client, req *http.Request) error {
	resp, err := c.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%s %s: HTTP %d", req.Method, req.URL.Path, resp.StatusCode)
	}
	return nil
}
