package torznab

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/fetch"
)

// JackettIndexer is an indexer configured in Jackett.
type JackettIndexer struct {
	ID    string // Jackett's id, used in its addresses (e.g. 1337x)
	Title string
	Type  string // public | semi-private | private
}

// JackettBase returns the address of Jackett from what was pasted: the bare address
// (http://jackett:9117), the dashboard or any Torznab address of one of its indexers.
func JackettBase(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("enter the address of Jackett, e.g. http://jackett:9117")
	}
	path := u.Path
	for _, cut := range []string{"/api/v2.0", "/UI/"} {
		if i := strings.Index(path, cut); i >= 0 {
			path = path[:i]
		}
	}
	u.Path, u.RawQuery, u.Fragment = strings.TrimRight(path, "/"), "", ""
	return u.String(), nil
}

// JackettTorznabURL is the Torznab address of one indexer.
func JackettTorznabURL(base, id string) string {
	return base + "/api/v2.0/indexers/" + url.PathEscape(id) + "/results/torznab/"
}

// JackettRSSURL is the RSS feed of one indexer (Jackett's "Copy RSS feed"): its newest releases
// in the categories given.
func JackettRSSURL(base, id, apiKey string, cats []int) string {
	c := make([]string, len(cats))
	for i, n := range cats {
		c[i] = fmt.Sprint(n)
	}
	v := url.Values{"apikey": {apiKey}, "t": {"search"}, "cat": {strings.Join(c, ",")}, "q": {""}}
	return JackettTorznabURL(base, id) + "api?" + v.Encode()
}

// JackettIndexerOf returns the id of the Jackett indexer an address points at ("" when none).
func JackettIndexerOf(addr string) string {
	_, rest, ok := strings.Cut(addr, "/api/v2.0/indexers/")
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, "/")
	id, _ = url.PathUnescape(id)
	return id
}

type jackettIndexersXML struct {
	XMLName  xml.Name `xml:"indexers"`
	Indexers []struct {
		ID         string `xml:"id,attr"`
		Configured string `xml:"configured,attr"`
		Title      string `xml:"title"`
		Type       string `xml:"type"`
	} `xml:"indexer"`
}

type torznabErrorXML struct {
	XMLName     xml.Name `xml:"error"`
	Code        string   `xml:"code,attr"`
	Description string   `xml:"description,attr"`
}

// JackettIndexers lists the indexers configured in Jackett, by title, through the Torznab
// "indexers" query of its aggregate indexer (it takes the API key, not the dashboard password).
func JackettIndexers(ctx context.Context, f core.Fetcher, base, apiKey string) ([]JackettIndexer, error) {
	v := url.Values{"apikey": {apiKey}, "t": {"indexers"}, "configured": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, JackettTorznabURL(base, "all")+"api?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var resp *http.Response
	if f != nil {
		resp, err = f.Do(ctx, req)
	} else {
		resp, err = http.DefaultClient.Do(req)
	}
	if err != nil {
		return nil, fmt.Errorf("Jackett: %w", fetch.RedactErr(err))
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("Jackett: %w", err)
	}
	var e torznabErrorXML
	if xml.Unmarshal(body, &e) == nil && e.XMLName.Local == "error" {
		return nil, fmt.Errorf("Jackett: %s (code %s)", e.Description, e.Code)
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("Jackett refused the API key")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Jackett: HTTP %d (is this the address of Jackett?)", resp.StatusCode)
	}
	var list jackettIndexersXML
	if err := xml.Unmarshal(body, &list); err != nil {
		return nil, errors.New("Jackett: the answer is not a list of indexers (is this the address of Jackett?)")
	}
	var out []JackettIndexer
	for _, ix := range list.Indexers {
		if ix.ID == "" || ix.ID == "all" || ix.Configured == "false" {
			continue
		}
		title := strings.TrimSpace(ix.Title)
		if title == "" {
			title = ix.ID
		}
		out = append(out, JackettIndexer{ID: ix.ID, Title: title, Type: ix.Type})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, nil
}
