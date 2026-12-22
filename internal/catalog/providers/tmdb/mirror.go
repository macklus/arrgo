package tmdb

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
)

// DefaultExportURL is where TMDB publishes its daily ID exports.
const DefaultExportURL = "https://files.tmdb.org/p/exports"

// ExportEntry is one line of a daily ID export.
type ExportEntry struct {
	ID         int64   `json:"id"`
	Title      string  `json:"original_title"`
	Name       string  `json:"original_name"`
	Popularity float64 `json:"popularity"`
	Adult      bool    `json:"adult"`
}

// ExportIDs reads the daily ID export of a kind for a date (movie_ids_MM_DD_YYYY.json.gz,
// tv_series_ids_...). Exports appear around 08:00 UTC, so callers use yesterday's date.
func (c *Client) ExportIDs(ctx context.Context, base string, kind core.MediaKind, day time.Time, minPopularity float64) ([]ExportEntry, error) {
	if base == "" {
		base = DefaultExportURL
	}
	name := "movie_ids"
	if kind == core.KindTV {
		name = "tv_series_ids"
	}
	u := fmt.Sprintf("%s/%s_%s.json.gz", strings.TrimRight(base, "/"), name, day.UTC().Format("01_02_2006"))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Minute}
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return nil, fmt.Errorf("tmdb export: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tmdb export %s: HTTP %d", u, resp.StatusCode)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("tmdb export: %w", err)
	}
	defer zr.Close()
	var out []ExportEntry
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var e ExportEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Adult || e.Popularity < minPopularity {
			continue
		}
		out = append(out, e)
	}
	return out, sc.Err()
}

// Changes returns the ids of a kind changed since start (at most 14 days back).
func (c *Client) Changes(ctx context.Context, kind core.MediaKind, start time.Time) ([]string, error) {
	path := "/movie/changes"
	if kind == core.KindTV {
		path = "/tv/changes"
	}
	var ids []string
	for page := 1; page <= 50; page++ {
		var res struct {
			Results []struct {
				ID    int64 `json:"id"`
				Adult bool  `json:"adult"`
			} `json:"results"`
			TotalPages int `json:"total_pages"`
		}
		v := url.Values{"start_date": {start.UTC().Format("2006-01-02")}, "page": {strconv.Itoa(page)}}
		if err := c.get(ctx, path, v, time.Hour, &res); err != nil {
			return ids, err
		}
		for _, r := range res.Results {
			if !r.Adult {
				ids = append(ids, strconv.FormatInt(r.ID, 10))
			}
		}
		if page >= res.TotalPages {
			break
		}
	}
	return ids, nil
}
