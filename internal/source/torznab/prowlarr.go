package torznab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/fetch"
)

// ProwlarrIndexer is an indexer configured in Prowlarr.
type ProwlarrIndexer struct {
	ID      int // Prowlarr's id, used in its addresses (http://prowlarr:9696/<id>/api)
	Name    string
	Enabled bool // enabled in Prowlarr
	Usenet  bool // a Newznab indexer (NZB files), not a torrent one
	Privacy string
}

// reProwlarrIndexerPath is the part of a Prowlarr address that points at one indexer:
// /<id>/api, /<id>/download…
var reProwlarrIndexerPath = regexp.MustCompile(`/\d+/(api|download)(/.*)?$`)

// ProwlarrBase returns the address of Prowlarr from what was pasted: the bare address
// (http://prowlarr:9696, with its URL base if any), a page of its interface or the Torznab
// address of one of its indexers.
func ProwlarrBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("enter the address of Prowlarr, e.g. http://prowlarr:9696")
	}
	path := strings.TrimRight(u.Path, "/")
	if i := strings.Index(path, "/api/v1"); i >= 0 {
		path = path[:i]
	}
	path = reProwlarrIndexerPath.ReplaceAllString(path, "")
	for _, page := range []string{"/indexers", "/search", "/history", "/settings", "/system"} {
		if i := strings.Index(path, page); i >= 0 {
			path = path[:i]
		}
	}
	u.Path, u.RawQuery, u.Fragment = strings.TrimRight(path, "/"), "", ""
	return u.String(), nil
}

// ProwlarrTorznabURL is the Torznab (or Newznab, for usenet) address of one indexer.
func ProwlarrTorznabURL(base string, id int) string {
	return base + "/" + strconv.Itoa(id) + "/api"
}

// ProwlarrRSSURL is a feed of the newest releases of one indexer in the categories given: an
// empty search, with the key in the query, as Prowlarr's own RSS links are.
func ProwlarrRSSURL(base string, id int, apiKey string, cats []int) string {
	c := make([]string, len(cats))
	for i, n := range cats {
		c[i] = fmt.Sprint(n)
	}
	v := url.Values{"apikey": {apiKey}, "t": {"search"}, "cat": {strings.Join(c, ",")}}
	return ProwlarrTorznabURL(base, id) + "?" + v.Encode()
}

// ProwlarrIndexerOf returns the id of the indexer of the Prowlarr at base that an address
// points at (0 when none).
func ProwlarrIndexerOf(base, addr string) int {
	rest, ok := strings.CutPrefix(addr, base+"/")
	if !ok {
		return 0
	}
	seg, tail, _ := strings.Cut(rest, "/")
	if !strings.HasPrefix(tail, "api") && !strings.HasPrefix(tail, "download") {
		return 0
	}
	id, err := strconv.Atoi(seg)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

type prowlarrIndexerJSON struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Enable   bool   `json:"enable"`
	Protocol string `json:"protocol"` // torrent | usenet
	Privacy  string `json:"privacy"`
}

// ProwlarrIndexers lists the indexers configured in Prowlarr, by name, with its API
// (/api/v1/indexer, which takes the API key).
func ProwlarrIndexers(ctx context.Context, f core.Fetcher, base, apiKey string) ([]ProwlarrIndexer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/indexer", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Accept", "application/json")
	var resp *http.Response
	if f != nil {
		resp, err = f.Do(ctx, req)
	} else {
		resp, err = http.DefaultClient.Do(req)
	}
	if err != nil {
		return nil, fmt.Errorf("Prowlarr: %w", fetch.RedactErr(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("Prowlarr: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("Prowlarr refused the API key (Settings → General → Security in Prowlarr)")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Prowlarr: HTTP %d (is this the address of Prowlarr?)", resp.StatusCode)
	}
	var list []prowlarrIndexerJSON
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, errors.New("Prowlarr: the answer is not a list of indexers (is this the address of Prowlarr?)")
	}
	var out []ProwlarrIndexer
	for _, ix := range list {
		if ix.ID <= 0 {
			continue
		}
		name := strings.TrimSpace(ix.Name)
		if name == "" {
			name = "Indexer " + strconv.Itoa(ix.ID)
		}
		out = append(out, ProwlarrIndexer{ID: ix.ID, Name: name, Enabled: ix.Enable,
			Usenet: strings.EqualFold(ix.Protocol, "usenet"), Privacy: ix.Privacy})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}
