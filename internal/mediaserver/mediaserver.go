// Package mediaserver avisa a Plex y Jellyfin (y Emby) con escaneo parcial por ruta.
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
)

// PathMap traduce rutas de arrgo (/data/media/...) a rutas del media server.
type PathMap struct{ From, To string }

func mapPath(p string, maps []PathMap) string {
	for _, m := range maps {
		if strings.HasPrefix(p, m.From) {
			return m.To + strings.TrimPrefix(p, m.From)
		}
	}
	return p
}

// Jellyfin usa POST /Library/Media/Updated (vale también para Emby).
type Jellyfin struct {
	BaseURL string
	APIKey  string
	Maps    []PathMap
	HTTP    *http.Client
}

func (j *Jellyfin) Name() string { return "jellyfin" }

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
	req.Header.Set("X-MediaBrowser-Token", j.APIKey)
	return do(client(j.HTTP), req)
}

// Plex usa GET /library/sections/{id}/refresh?path=... ; la sección se deduce por ruta.
type Plex struct {
	BaseURL string
	Token   string
	Maps    []PathMap
	HTTP    *http.Client
}

func (p *Plex) Name() string { return "plex" }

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
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%s %s: HTTP %d", req.Method, req.URL.Path, resp.StatusCode)
	}
	return nil
}
