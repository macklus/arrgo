package metanode

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata/metadb"
)

// Defaults of the IMDb source.
const (
	DefaultIMDbDatasets = "https://datasets.imdbws.com"
	DefaultWikidata     = "https://query.wikidata.org/sparql"
)

// IMDbSource mirrors movies and series (with their episodes) from the IMDb TSV datasets,
// keeping titles with at least MinVotes votes, and adds their TMDB ids from Wikidata so
// IMDb ids resolve offline and TMDB-less instances still find titles.
type IMDbSource struct {
	DatasetURL  string // datasets base ("" = IMDb's)
	WikidataURL string // SPARQL endpoint ("" = Wikidata's, "off" = no cross ids)
	MinVotes    int
	MaxItems    int // per kind, most voted first (0 = no limit)
	Client      *http.Client
	Log         *slog.Logger
}

func (s *IMDbSource) Provider() string        { return "imdb" }
func (s *IMDbSource) Kinds() []core.MediaKind { return []core.MediaKind{core.KindMovie, core.KindTV} }

func (s *IMDbSource) base() string {
	if s.DatasetURL == "" {
		return DefaultIMDbDatasets
	}
	return strings.TrimRight(s.DatasetURL, "/")
}

// tsv streams a gzipped dataset, skipping the header line.
func (s *IMDbSource) tsv(ctx context.Context, file string, fn func(cols []string)) (string, error) {
	resp, err := open(ctx, s.Client, s.base()+"/"+file)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	zr, err := gzip.NewReader(bufio.NewReaderSize(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		// IMDb's TSV does not quote: split on tabs only.
		fn(strings.Split(sc.Text(), "\t"))
	}
	return resp.Header.Get("Last-Modified"), sc.Err()
}

func nullable(v string) string {
	if v == `\N` {
		return ""
	}
	return v
}

type imdbEpisode struct {
	id, parent      string
	season, episode int
	title           string
	year            int
}

// Sync rebuilds the mirror when the datasets changed (IMDb refreshes them daily).
func (s *IMDbSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	minVotes := s.MinVotes
	if minVotes <= 0 {
		minVotes = 1000
	}
	votes := map[string]int{}
	stamp, err := s.tsv(ctx, "title.ratings.tsv.gz", func(c []string) {
		if len(c) >= 3 {
			if n, _ := strconv.Atoi(c[2]); n >= minVotes {
				votes[c[0]] = n
			}
		}
	})
	if err != nil {
		return fmt.Errorf("imdb ratings: %w", err)
	}
	if stamp != "" && stamp == db.State(ctx, "dataset") {
		return nil
	}
	// Episodes of the series kept (their own votes do not matter).
	episodes := map[string]*imdbEpisode{}
	if _, err := s.tsv(ctx, "title.episode.tsv.gz", func(c []string) {
		if len(c) < 4 {
			return
		}
		if _, ok := votes[c[1]]; !ok {
			return
		}
		se, err1 := strconv.Atoi(nullable(c[2]))
		ep, err2 := strconv.Atoi(nullable(c[3]))
		if err1 != nil || err2 != nil {
			return
		}
		episodes[c[0]] = &imdbEpisode{id: c[0], parent: c[1], season: se, episode: ep}
	}); err != nil {
		return fmt.Errorf("imdb episodes: %w", err)
	}
	var movies, series []metadb.Record
	if _, err := s.tsv(ctx, "title.basics.tsv.gz", func(c []string) {
		if len(c) < 9 || c[4] == "1" { // adult titles are skipped
			return
		}
		if ep, ok := episodes[c[0]]; ok {
			ep.title = c[2]
			ep.year, _ = strconv.Atoi(nullable(c[5]))
			return
		}
		n, ok := votes[c[0]]
		if !ok {
			return
		}
		e := core.Entity{Title: c[2], IDs: map[string]string{"imdb": c[0]}, Extra: map[string]string{}}
		e.Year, _ = strconv.Atoi(nullable(c[5]))
		if c[3] != c[2] && nullable(c[3]) != "" {
			e.Extra["original_title"] = c[3]
		}
		if rt := nullable(c[7]); rt != "" {
			e.Extra["runtime"] = rt
		}
		if g := nullable(c[8]); g != "" {
			e.Extra["genres"] = strings.ReplaceAll(g, ",", ", ")
			if strings.Contains(g, "Animation") {
				e.Extra["genre_animation"] = "true"
			}
		}
		r := metadb.Record{ID: c[0], Popularity: float64(n)}
		switch c[1] {
		case "movie", "tvMovie":
			e.Kind, r.Kind = core.KindMovie, core.KindMovie
			r.Entity = &e
			movies = append(movies, r)
		case "tvSeries", "tvMiniSeries":
			e.Kind, r.Kind = core.KindTV, core.KindTV
			e.Extra["status"] = "Continuing"
			if nullable(c[6]) != "" || c[1] == "tvMiniSeries" {
				e.Extra["status"] = "Ended"
			}
			r.Entity = &e
			series = append(series, r)
		}
	}); err != nil {
		return fmt.Errorf("imdb titles: %w", err)
	}
	// Episodes as children, in order, with absolute numbers like the TMDB provider.
	byParent := map[string][]*imdbEpisode{}
	for _, ep := range episodes {
		byParent[ep.parent] = append(byParent[ep.parent], ep)
	}
	for _, r := range series {
		eps := byParent[r.ID]
		sort.Slice(eps, func(i, j int) bool {
			if eps[i].season != eps[j].season {
				return eps[i].season < eps[j].season
			}
			return eps[i].episode < eps[j].episode
		})
		abs := 0
		for _, ep := range eps {
			child := core.Entity{Kind: core.KindTV, Title: ep.title, Season: ep.season, Episode: ep.episode, Year: ep.year,
				IDs: map[string]string{"imdb": ep.id}, Extra: map[string]string{}}
			if ep.season > 0 {
				abs++
				child.Extra["absolute"] = strconv.Itoa(abs)
			}
			r.Entity.Children = append(r.Entity.Children, child)
		}
	}
	movies, series = mostVoted(movies, s.MaxItems), mostVoted(series, s.MaxItems)
	// TMDB ids from Wikidata (optional: a failure only loses the cross ids).
	if s.WikidataURL != "off" {
		for _, kv := range []struct {
			recs []metadb.Record
			prop string
		}{{movies, "P4947"}, {series, "P4983"}} {
			ids, err := s.wikidata(ctx, kv.prop)
			if err != nil {
				if s.Log != nil {
					s.Log.Warn("wikidata cross ids unavailable", "err", err)
				}
				continue
			}
			for _, r := range kv.recs {
				if t := ids[r.ID]; t != "" {
					r.Entity.IDs["tmdb"] = t
				}
			}
		}
	}
	bt := newBatcher(db, now)
	for _, r := range append(movies, series...) {
		if err := bt.add(ctx, r); err != nil {
			return err
		}
	}
	if err := bt.flush(ctx); err != nil {
		return err
	}
	removed, err := db.Sweep(ctx, s.Kinds(), now)
	if err != nil {
		return err
	}
	if s.Log != nil {
		s.Log.Info("imdb datasets imported", "movies", len(movies), "series", len(series), "removed", removed)
	}
	return db.SetState(ctx, "dataset", stamp)
}

func mostVoted(recs []metadb.Record, n int) []metadb.Record {
	if n <= 0 || len(recs) <= n {
		return recs
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Popularity > recs[j].Popularity })
	return recs[:n]
}

// wikidata returns IMDb id → TMDB id for one Wikidata property (P4947 movies, P4983 series).
func (s *IMDbSource) wikidata(ctx context.Context, prop string) (map[string]string, error) {
	endpoint := s.WikidataURL
	if endpoint == "" {
		endpoint = DefaultWikidata
	}
	q := "SELECT ?imdb ?tmdb WHERE { ?item wdt:P345 ?imdb ; wdt:" + prop + " ?tmdb . }"
	resp, err := open(ctx, s.Client, endpoint+"?query="+url.QueryEscape(q), "Accept", "text/csv")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	rows, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, row := range rows {
		if i == 0 || len(row) < 2 || !strings.HasPrefix(row[0], "tt") {
			continue
		}
		if _, dup := out[row[0]]; !dup {
			out[row[0]] = row[1]
		}
	}
	return out, nil
}
