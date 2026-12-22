// Package usenet holds the usenet download clients: SABnzbd and NZBGet. arrgo fetches the NZB
// itself (through the Cloudflare-aware fetcher, with the indexer's key in the link) and uploads it.
package usenet

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
)

func fetchNZB(ctx context.Context, f core.Fetcher, ref core.SourceRef) ([]byte, string, error) {
	link := download.StripPrefix(ref)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", err
	}
	var resp *http.Response
	if f != nil {
		resp, err = f.Do(ctx, req)
	} else {
		resp, err = (&http.Client{Timeout: time.Minute}).Do(req)
		err = fetch.RedactErr(err)
	}
	if err != nil {
		return nil, "", fmt.Errorf("fetch nzb: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, "", fmt.Errorf("fetch nzb: HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, "", err
	}
	if !bytes.Contains(b[:min(len(b), 4096)], []byte("<nzb")) {
		return nil, "", errors.New("the link did not return an NZB")
	}
	return b, "", nil
}

func nzbName(r core.Release) string {
	n := strings.NewReplacer("/", "_", "\\", "_").Replace(r.Title)
	if n == "" {
		n = path.Base(download.StripPrefix(r.Ref))
	}
	return n + ".nzb"
}

func handlesNZB(ref core.SourceRef) bool { return download.Scheme(ref) == download.SchemeNZB }

// SABnzbd talks to SABnzbd's API.
type SABnzbd struct {
	Label    string
	URL      string
	APIKey   string
	Category string
	PathMaps []download.PathMap
	Fetch    core.Fetcher
	HTTP     *http.Client
}

var _ core.Downloader = (*SABnzbd)(nil)

func (s *SABnzbd) Name() string {
	if s.Label != "" {
		return s.Label
	}
	return "sabnzbd"
}

func (s *SABnzbd) Handles(ref core.SourceRef) bool { return handlesNZB(ref) }

func (s *SABnzbd) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: time.Minute}
}

func (s *SABnzbd) api(ctx context.Context, v url.Values, out any) error {
	v.Set("apikey", s.APIKey)
	v.Set("output", "json")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.URL, "/")+"/api?"+v.Encode(), nil)
	if err != nil {
		return err
	}
	resp, err := s.client().Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return fmt.Errorf("sabnzbd: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("sabnzbd: HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Test checks the URL and the API key.
func (s *SABnzbd) Test(ctx context.Context) error {
	var out struct {
		Version string `json:"version"`
		Error   string `json:"error"`
	}
	if err := s.api(ctx, url.Values{"mode": {"version"}}, &out); err != nil {
		return err
	}
	var q struct {
		Error string `json:"error"`
	}
	if err := s.api(ctx, url.Values{"mode": {"queue"}, "limit": {"1"}}, &q); err != nil {
		return err
	}
	if q.Error != "" {
		return fmt.Errorf("sabnzbd: %s", q.Error)
	}
	return nil
}

// Add uploads the NZB; the client reference is SABnzbd's nzo id.
func (s *SABnzbd) Add(ctx context.Context, r core.Release) (string, error) {
	nzb, _, err := fetchNZB(ctx, s.Fetch, r.Ref)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("name", nzbName(r))
	fw.Write(nzb)
	mw.Close()
	v := url.Values{"mode": {"addfile"}, "apikey": {s.APIKey}, "output": {"json"}, "nzbname": {r.Title}}
	if s.Category != "" {
		v.Set("cat", s.Category)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.URL, "/")+"/api?"+v.Encode(), &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := s.client().Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return "", fmt.Errorf("sabnzbd: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		Status bool     `json:"status"`
		IDs    []string `json:"nzo_ids"`
		Error  string   `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("sabnzbd: %w", err)
	}
	if !out.Status || len(out.IDs) == 0 {
		return "", fmt.Errorf("sabnzbd refused the NZB: %s", out.Error)
	}
	return out.IDs[0], nil
}

// Status looks for the job in the queue, then in the history.
func (s *SABnzbd) Status(ctx context.Context, id string) (core.Progress, error) {
	var q struct {
		Queue struct {
			Slots []struct {
				ID         string `json:"nzo_id"`
				Percentage string `json:"percentage"`
				Status     string `json:"status"`
			} `json:"slots"`
		} `json:"queue"`
	}
	if err := s.api(ctx, url.Values{"mode": {"queue"}, "nzo_ids": {id}}, &q); err != nil {
		return core.Progress{}, err
	}
	for _, sl := range q.Queue.Slots {
		if sl.ID == id {
			pct, _ := strconv.ParseFloat(sl.Percentage, 64)
			return core.Progress{Percent: pct, Message: sl.Status}, nil
		}
	}
	var h struct {
		History struct {
			Slots []struct {
				ID      string `json:"nzo_id"`
				Status  string `json:"status"`
				Storage string `json:"storage"`
				Fail    string `json:"fail_message"`
			} `json:"slots"`
		} `json:"history"`
	}
	if err := s.api(ctx, url.Values{"mode": {"history"}, "nzo_ids": {id}}, &h); err != nil {
		return core.Progress{}, err
	}
	for _, sl := range h.History.Slots {
		if sl.ID != id {
			continue
		}
		switch sl.Status {
		case "Completed":
			return core.Progress{Done: true, Percent: 100, Path: download.ToLocal(sl.Storage, s.PathMaps), SeedDone: true}, nil
		case "Failed":
			return core.Progress{Failed: true, Message: sl.Fail}, nil
		default: // Verifying, Repairing, Extracting...
			return core.Progress{Percent: 100, Message: sl.Status}, nil
		}
	}
	return core.Progress{}, fmt.Errorf("sabnzbd job %s: %w", id, core.ErrNotFound)
}

// Remove deletes the job from the queue and the history.
func (s *SABnzbd) Remove(ctx context.Context, id string, deleteData bool) error {
	var out map[string]any
	del := "0"
	if deleteData {
		del = "1"
	}
	if err := s.api(ctx, url.Values{"mode": {"queue"}, "name": {"delete"}, "value": {id}, "del_files": {del}}, &out); err != nil {
		return err
	}
	return s.api(ctx, url.Values{"mode": {"history"}, "name": {"delete"}, "value": {id}, "del_files": {del}}, &out)
}

// NZBGet talks to NZBGet's JSON-RPC API.
type NZBGet struct {
	Label    string
	URL      string
	User     string
	Password string
	Category string
	PathMaps []download.PathMap
	Fetch    core.Fetcher
	HTTP     *http.Client
}

var _ core.Downloader = (*NZBGet)(nil)

func (n *NZBGet) Name() string {
	if n.Label != "" {
		return n.Label
	}
	return "nzbget"
}

func (n *NZBGet) Handles(ref core.SourceRef) bool { return handlesNZB(ref) }

func (n *NZBGet) rpc(ctx context.Context, method string, params []any, out any) error {
	body, _ := json.Marshal(map[string]any{"version": "1.1", "method": method, "params": params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(n.URL, "/")+"/jsonrpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if n.User != "" {
		req.SetBasicAuth(n.User, n.Password)
	}
	hc := n.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: time.Minute}
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return fmt.Errorf("nzbget: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("nzbget %s: HTTP %d", method, resp.StatusCode)
	}
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return fmt.Errorf("nzbget %s: %w", method, err)
	}
	if env.Error != nil {
		return fmt.Errorf("nzbget %s: %s", method, env.Error.Message)
	}
	if out != nil {
		return json.Unmarshal(env.Result, out)
	}
	return nil
}

// Test checks the connection and credentials.
func (n *NZBGet) Test(ctx context.Context) error {
	var v string
	return n.rpc(ctx, "version", nil, &v)
}

// Add uploads the NZB; the client reference is NZBGet's NZBID.
func (n *NZBGet) Add(ctx context.Context, r core.Release) (string, error) {
	nzb, _, err := fetchNZB(ctx, n.Fetch, r.Ref)
	if err != nil {
		return "", err
	}
	var id int64
	params := []any{nzbName(r), base64.StdEncoding.EncodeToString(nzb), n.Category, 0, false, false, "", 0, "SCORE", []any{}}
	if err := n.rpc(ctx, "append", params, &id); err != nil {
		return "", err
	}
	if id <= 0 {
		return "", errors.New("nzbget refused the NZB")
	}
	return strconv.FormatInt(id, 10), nil
}

// Status looks for the job in the queue, then in the history.
func (n *NZBGet) Status(ctx context.Context, ref string) (core.Progress, error) {
	id, _ := strconv.ParseInt(ref, 10, 64)
	var groups []struct {
		NZBID           int64  `json:"NZBID"`
		FileSizeMB      int64  `json:"FileSizeMB"`
		RemainingSizeMB int64  `json:"RemainingSizeMB"`
		Status          string `json:"Status"`
	}
	if err := n.rpc(ctx, "listgroups", []any{0}, &groups); err != nil {
		return core.Progress{}, err
	}
	for _, g := range groups {
		if g.NZBID == id {
			p := core.Progress{Message: g.Status}
			if g.FileSizeMB > 0 {
				p.Percent = float64(g.FileSizeMB-g.RemainingSizeMB) * 100 / float64(g.FileSizeMB)
			}
			return p, nil
		}
	}
	var hist []struct {
		NZBID   int64  `json:"NZBID"`
		Status  string `json:"Status"`
		DestDir string `json:"DestDir"`
	}
	if err := n.rpc(ctx, "history", []any{false}, &hist); err != nil {
		return core.Progress{}, err
	}
	for _, h := range hist {
		if h.NZBID != id {
			continue
		}
		if strings.HasPrefix(h.Status, "SUCCESS") {
			return core.Progress{Done: true, Percent: 100, Path: download.ToLocal(h.DestDir, n.PathMaps), SeedDone: true}, nil
		}
		return core.Progress{Failed: true, Message: "NZBGet: " + h.Status}, nil
	}
	return core.Progress{}, fmt.Errorf("nzbget job %s: %w", ref, core.ErrNotFound)
}

// Remove deletes the job from the queue or the history.
func (n *NZBGet) Remove(ctx context.Context, ref string, deleteData bool) error {
	id, _ := strconv.ParseInt(ref, 10, 64)
	cmd := "HistoryDelete"
	if deleteData {
		cmd = "HistoryFinalDelete"
	}
	var ok bool
	_ = n.rpc(ctx, "editqueue", []any{"GroupFinalDelete", "", []int64{id}}, &ok)
	return n.rpc(ctx, "editqueue", []any{cmd, "", []int64{id}}, &ok)
}
