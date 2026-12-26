// Package qbit is the qBittorrent download client (WebUI API v2).
package qbit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
)

// Client talks to one qBittorrent instance.
type Client struct {
	Label    string
	URL      string
	Username string
	Password string
	Category string  // e.g. "arrgo"
	SavePath string  // optional, as qBittorrent sees it
	RatioMax float64 // 0 = client default
	SeedMin  int     // 0 = client default
	PathMaps []download.PathMap
	Fetch    core.Fetcher // fetches .torrent links (Cloudflare-aware)
	HTTP     *http.Client
	mu       sync.Mutex
	loggedIn bool
}

var _ core.Downloader = (*Client)(nil)

func (c *Client) Name() string {
	if c.Label != "" {
		return c.Label
	}
	return "qbittorrent"
}

// Handles magnets and torrent links.
func (c *Client) Handles(ref core.SourceRef) bool {
	s := download.Scheme(ref)
	return s == download.SchemeMagnet || s == download.SchemeTorrent
}

func (c *Client) http() *http.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.HTTP == nil {
		jar, _ := cookiejar.New(nil)
		c.HTTP = &http.Client{Jar: jar, Timeout: 60 * time.Second}
	}
	return c.HTTP
}

func (c *Client) api(p string) string { return strings.TrimRight(c.URL, "/") + "/api/v2/" + p }

func (c *Client) login(ctx context.Context) error {
	form := url.Values{"username": {c.Username}, "password": {c.Password}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.api("auth/login"), strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.URL)
	resp, err := c.http().Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return fmt.Errorf("qbittorrent login: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	// qBittorrent 4.x answers 200 "Ok." or 200 "Fails."; 5.x answers 204 No Content on success
	// and 401 on bad credentials. 403 means the client IP is banned after too many failures.
	switch {
	case resp.StatusCode == http.StatusForbidden:
		return errors.New("qbittorrent login refused (HTTP 403): this IP is banned after too many failed logins; restart qBittorrent or wait")
	case resp.StatusCode < 200 || resp.StatusCode > 299 || strings.TrimSpace(string(b)) == "Fails.":
		return fmt.Errorf("qbittorrent login refused (HTTP %d): check username and password", resp.StatusCode)
	}
	c.mu.Lock()
	c.loggedIn = true
	c.mu.Unlock()
	return nil
}

// do sends a request, logging in again once on 403.
func (c *Client) do(ctx context.Context, build func() (*http.Request, error)) ([]byte, error) {
	for attempt := 0; attempt < 2; attempt++ {
		req, err := build()
		if err != nil {
			return nil, err
		}
		req = req.WithContext(ctx)
		req.Header.Set("Referer", c.URL)
		resp, err := c.http().Do(req)
		err = fetch.RedactErr(err)
		if err != nil {
			return nil, fmt.Errorf("qbittorrent: %w", err)
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden && attempt == 0 {
			if err := c.login(ctx); err != nil {
				return nil, err
			}
			continue
		}
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("qbittorrent %s: HTTP %d %s", req.URL.Path, resp.StatusCode, strings.TrimSpace(string(b)))
		}
		return b, nil
	}
	return nil, errors.New("qbittorrent: not authorised")
}

// Version returns the WebUI API version (also a connectivity test).
func (c *Client) Version(ctx context.Context) (string, error) {
	b, err := c.do(ctx, func() (*http.Request, error) { return http.NewRequest(http.MethodGet, c.api("app/webapiVersion"), nil) })
	return strings.TrimSpace(string(b)), err
}

// Test checks the connection and credentials.
func (c *Client) Test(ctx context.Context) error {
	_, err := c.Version(ctx)
	return err
}

var reHex40 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// MagnetHash extracts the info-hash of a magnet link (hex, lower case), or "" when the link
// has no valid one. Only the xt parameters count, so a hash written in another parameter
// (the display name, say) cannot stand in for the real one.
func MagnetHash(magnet string) string {
	_, query, ok := strings.Cut(magnet, "?")
	if !ok || !strings.HasPrefix(strings.ToLower(magnet), "magnet:") {
		return ""
	}
	q, err := url.ParseQuery(query)
	if err != nil {
		return ""
	}
	for k, vs := range q {
		if !strings.EqualFold(k, "xt") && !strings.HasPrefix(strings.ToLower(k), "xt.") {
			continue
		}
		for _, v := range vs {
			h, ok := strings.CutPrefix(strings.ToLower(v), "urn:btih:")
			if !ok {
				continue
			}
			if len(h) == 32 { // base32
				if b, err := base32Decode(strings.ToUpper(h)); err == nil {
					h = fmt.Sprintf("%x", b)
				}
			}
			if reHex40.MatchString(h) {
				return h
			}
		}
	}
	return ""
}

// validHash refuses references that are not one info-hash: qBittorrent reads "all" or a
// "|"-separated list in the hashes parameter.
func validHash(hash string) error {
	if !reHex40.MatchString(hash) {
		return fmt.Errorf("torrent %q: not an info-hash: %w", hash, core.ErrNotFound)
	}
	return nil
}

// fetchTorrent downloads a .torrent link. Some indexers redirect to a magnet instead.
func (c *Client) fetchTorrent(ctx context.Context, link string) (data []byte, magnet string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", err
	}
	noRedirect := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme == "magnet" {
			return http.ErrUseLastResponse
		}
		if len(via) > 10 {
			return errors.New("too many redirects")
		}
		return nil
	}}
	var resp *http.Response
	if c.Fetch != nil {
		resp, err = c.Fetch.Do(ctx, req)
	} else {
		resp, err = noRedirect.Do(req)
		err = fetch.RedactErr(err)
	}
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) && strings.HasPrefix(uerr.URL, "magnet:") {
			return nil, uerr.URL, nil
		}
		return nil, "", fmt.Errorf("fetch torrent: %w", err)
	}
	defer resp.Body.Close()
	if loc := resp.Header.Get("Location"); strings.HasPrefix(loc, "magnet:") {
		return nil, loc, nil
	}
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("fetch torrent: HTTP %d", resp.StatusCode)
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, "", err
	}
	if bytes.HasPrefix(data, []byte("magnet:")) {
		return nil, strings.TrimSpace(string(data)), nil
	}
	return data, "", nil
}

// Add sends a release to qBittorrent. The client reference is the info-hash.
func (c *Client) Add(ctx context.Context, r core.Release) (string, error) {
	ref := string(r.Ref)
	var torrent []byte
	magnet := ""
	if download.Scheme(r.Ref) == download.SchemeMagnet {
		magnet = ref
	} else {
		var err error
		if torrent, magnet, err = c.fetchTorrent(ctx, download.StripPrefix(r.Ref)); err != nil {
			return "", err
		}
	}
	hash := ""
	if magnet != "" {
		hash = MagnetHash(magnet)
	} else {
		var err error
		if hash, err = InfoHash(torrent); err != nil {
			return "", err
		}
	}
	if hash == "" {
		return "", errors.New("cannot work out the torrent hash")
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	field := func(k, v string) {
		if v != "" {
			mw.WriteField(k, v)
		}
	}
	if magnet != "" {
		field("urls", magnet)
	} else {
		fw, _ := mw.CreateFormFile("torrents", hash+".torrent")
		fw.Write(torrent)
	}
	field("category", c.Category)
	field("savepath", c.SavePath)
	field("tags", "arrgo")
	field("paused", "false")
	field("stopped", "false")
	if minutes := r.MinSeedDays * 24 * 60; minutes > 0 {
		// The tracker's minimum: seed that long (or this client's longer limit), and no ratio
		// limit, which could stop it sooner.
		field("seedingTimeLimit", strconv.Itoa(max(minutes, c.SeedMin)))
		field("ratioLimit", "-1")
	} else {
		if c.RatioMax > 0 {
			field("ratioLimit", strconv.FormatFloat(c.RatioMax, 'f', 2, 64))
		}
		if c.SeedMin > 0 {
			field("seedingTimeLimit", strconv.Itoa(c.SeedMin))
		}
	}
	mw.Close()
	body := buf.Bytes()
	ct := mw.FormDataContentType()
	if c.Category != "" {
		c.ensureCategory(ctx)
	}
	b, err := c.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, c.api("torrents/add"), bytes.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", ct)
		}
		return req, err
	})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(string(b)) == "Fails." {
		return "", errors.New("qbittorrent refused the torrent")
	}
	return hash, nil
}

func (c *Client) ensureCategory(ctx context.Context) {
	form := url.Values{"category": {c.Category}, "savePath": {c.SavePath}}.Encode()
	_, _ = c.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, c.api("torrents/createCategory"), strings.NewReader(form))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		return req, err
	})
}

type torrentInfo struct {
	Hash        string  `json:"hash"`
	Name        string  `json:"name"`
	State       string  `json:"state"`
	Progress    float64 `json:"progress"`
	ContentPath string  `json:"content_path"`
	SavePath    string  `json:"save_path"`
	Ratio       float64 `json:"ratio"`
	RatioLimit  float64 `json:"ratio_limit"`
	SeedingTime int64   `json:"seeding_time"`  // seconds seeded
	CompletedOn int64   `json:"completion_on"` // when it finished (Unix), for old versions without seeding_time
	AmountLeft  int64   `json:"amount_left"`
}

// Status reports the progress of a torrent.
func (c *Client) Status(ctx context.Context, hash string) (core.Progress, error) {
	if err := validHash(hash); err != nil {
		return core.Progress{}, err
	}
	b, err := c.do(ctx, func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, c.api("torrents/info?hashes="+url.QueryEscape(hash)), nil)
	})
	if err != nil {
		return core.Progress{}, err
	}
	var infos []torrentInfo
	if err := json.Unmarshal(b, &infos); err != nil {
		return core.Progress{}, fmt.Errorf("qbittorrent info: %w", err)
	}
	if len(infos) == 0 {
		return core.Progress{}, fmt.Errorf("torrent %s: %w", hash, core.ErrNotFound)
	}
	t := infos[0]
	p := core.Progress{Percent: t.Progress * 100, Message: t.State}
	path := t.ContentPath
	if path == "" {
		path = strings.TrimRight(t.SavePath, "/") + "/" + t.Name
	}
	p.Path = download.ToLocal(path, c.PathMaps)
	switch t.State {
	case "error", "missingFiles":
		p.Failed = true
		p.Message = "qBittorrent reports " + t.State
	case "uploading", "stalledUP", "pausedUP", "stoppedUP", "queuedUP", "forcedUP", "checkingUP":
		p.Done = t.Progress >= 1
	default:
		p.Done = t.Progress >= 1 && t.AmountLeft == 0
	}
	p.SeedDone = t.State == "pausedUP" || t.State == "stoppedUP"
	switch {
	case t.SeedingTime > 0:
		p.Seeding = time.Duration(t.SeedingTime) * time.Second
	case p.Done && t.CompletedOn > 0:
		p.Seeding = time.Since(time.Unix(t.CompletedOn, 0))
	}
	return p, nil
}

// Remove deletes a torrent, with or without its data.
func (c *Client) Remove(ctx context.Context, hash string, deleteData bool) error {
	if err := validHash(hash); err != nil {
		return err
	}
	form := url.Values{"hashes": {hash}, "deleteFiles": {strconv.FormatBool(deleteData)}}.Encode()
	_, err := c.do(ctx, func() (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, c.api("torrents/delete"), strings.NewReader(form))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		return req, err
	})
	return err
}
