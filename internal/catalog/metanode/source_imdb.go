package metanode

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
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
//
// MinVotes 0 keeps every movie and series, also those without a rating. Memory stays
// small with the whole catalog (about 1.3 million titles and 9 million episodes): movies
// are written as they are read, series and episodes go to the scratch table on disk
// (episodes keyed by series and number), and each series is then written with its
// episodes in small batches and dropped. Only numeric ids stay in memory.
func (s *IMDbSource) Sync(ctx context.Context, db *metadb.DB, now time.Time) error {
	minVotes := s.MinVotes
	votes := map[int32]int32{}
	stage(ctx, 1, 4, "title.ratings.tsv.gz")
	stamp, err := s.tsv(ctx, "title.ratings.tsv.gz", func(c []string) {
		if len(c) >= 3 {
			if n, _ := strconv.Atoi(c[2]); n >= minVotes && n > 0 {
				if id, ok := imdbNum(c[0]); ok {
					votes[id] = int32(min(n, 1<<31-1))
				}
			}
		}
	})
	if err != nil {
		return fmt.Errorf("imdb ratings: %w", err)
	}
	if stamp != "" && stamp == db.State(ctx, "dataset") {
		return nil
	}
	kept := func(tconst string) (int, bool) {
		id, ok := imdbNum(tconst)
		if !ok {
			return 0, false
		}
		n, rated := votes[id]
		return int(n), rated || minVotes <= 0
	}
	// TMDB ids from Wikidata (optional: a failure only loses the cross ids).
	tmdbIDs := map[core.MediaKind]map[string]string{}
	if s.WikidataURL != "off" {
		for kind, prop := range map[core.MediaKind]string{core.KindMovie: "P4947", core.KindTV: "P4983"} {
			ids, err := s.wikidata(ctx, prop)
			if err != nil {
				if s.Log != nil {
					s.Log.Warn("wikidata cross ids unavailable", "err", err)
				}
				continue
			}
			tmdbIDs[kind] = ids
		}
	}
	if err := db.ClearScratch(ctx); err != nil {
		return err
	}
	defer db.ClearScratch(context.WithoutCancel(ctx))
	scratch := newScratchWriter(db)
	bt := newBatcher(db, now)
	var movies []metadb.Record // only collected when MaxItems caps them
	type seriesRef struct {
		id    string
		votes int32
	}
	var series []seriesRef
	keptSeries := map[int32]struct{}{}
	nMovies := 0
	// Titles: movies are written at once; series ("s/<id>", JSON) and episode titles
	// ("t/<id>") go to the scratch table.
	stage(ctx, 2, 4, "title.basics.tsv.gz")
	if _, err := s.tsv(ctx, "title.basics.tsv.gz", func(c []string) {
		if len(c) < 9 || c[4] == "1" || err != nil { // adult titles are skipped
			return
		}
		if c[1] == "tvEpisode" {
			err = scratch.add(ctx, "t/"+c[0], c[2]+"\t"+nullable(c[5]))
			return
		}
		var kind core.MediaKind
		switch c[1] {
		case "movie", "tvMovie":
			kind = core.KindMovie
		case "tvSeries", "tvMiniSeries":
			kind = core.KindTV
		default:
			return
		}
		n, ok := kept(c[0])
		if !ok {
			return
		}
		e := core.Entity{Kind: kind, Title: c[2], IDs: map[string]string{"imdb": c[0]}, Extra: map[string]string{}}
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
		if t := tmdbIDs[kind][c[0]]; t != "" {
			e.IDs["tmdb"] = t
		}
		r := metadb.Record{Kind: kind, ID: c[0], Popularity: float64(n), Entity: &e}
		switch {
		case kind == core.KindTV:
			e.Extra["status"] = "Continuing"
			if nullable(c[6]) != "" || c[1] == "tvMiniSeries" {
				e.Extra["status"] = "Ended"
			}
			b, jerr := json.Marshal(e)
			if jerr != nil {
				err = jerr
				return
			}
			series = append(series, seriesRef{id: c[0], votes: int32(n)})
			err = scratch.add(ctx, "s/"+c[0], string(b))
		case s.MaxItems > 0:
			movies = append(movies, r)
		default:
			nMovies++
			err = bt.add(ctx, r)
		}
	}); err != nil {
		return fmt.Errorf("imdb titles: %w", err)
	}
	if err == nil {
		err = scratch.flush(ctx)
	}
	if err == nil {
		err = bt.flush(ctx)
	}
	if err != nil {
		return fmt.Errorf("imdb titles: %w", err)
	}
	if s.MaxItems > 0 && len(series) > s.MaxItems {
		sort.Slice(series, func(i, j int) bool { return series[i].votes > series[j].votes })
		series = series[:s.MaxItems]
	}
	for _, sr := range series {
		if id, ok := imdbNum(sr.id); ok {
			keptSeries[id] = struct{}{}
		}
	}
	// Episodes of the series kept, by series and number: "p/<series>/<season><episode>/<id>".
	stage(ctx, 3, 4, "title.episode.tsv.gz")
	if _, err := s.tsv(ctx, "title.episode.tsv.gz", func(c []string) {
		if len(c) < 4 || err != nil {
			return
		}
		if id, ok := imdbNum(c[1]); !ok {
			return
		} else if _, kept := keptSeries[id]; !kept {
			return
		}
		se, err1 := strconv.Atoi(nullable(c[2]))
		ep, err2 := strconv.Atoi(nullable(c[3]))
		if err1 != nil || err2 != nil {
			return
		}
		titleYear := db.Scratch(ctx, "t/"+c[0])
		err = scratch.add(ctx, fmt.Sprintf("p/%s/%05d%06d/%s", c[1], se, ep, c[0]), titleYear)
	}); err != nil {
		return fmt.Errorf("imdb episodes: %w", err)
	}
	if err == nil {
		err = scratch.flush(ctx)
	}
	if err != nil {
		return fmt.Errorf("imdb episodes: %w", err)
	}
	keptSeries = nil
	// Series with their episodes as children, in order, with absolute numbers like the
	// TMDB provider; written 100 at a time.
	stage(ctx, 4, 4, "series and episodes")
	for i, sr := range series {
		if i%100 == 0 {
			advance(ctx, int64(i), int64(len(series)))
		}
		var e core.Entity
		if err := json.Unmarshal([]byte(db.Scratch(ctx, "s/"+sr.id)), &e); err != nil {
			continue
		}
		eps, err := db.ScratchPrefix(ctx, "p/"+sr.id+"/")
		if err != nil {
			return err
		}
		abs := 0
		for _, kv := range eps {
			parts := strings.Split(kv[0], "/") // p, series, number, id
			if len(parts) != 4 || len(parts[2]) != 11 {
				continue
			}
			se, _ := strconv.Atoi(parts[2][:5])
			ep, _ := strconv.Atoi(parts[2][5:])
			title, year, _ := strings.Cut(kv[1], "\t")
			child := core.Entity{Kind: core.KindTV, Title: title, Season: se, Episode: ep,
				IDs: map[string]string{"imdb": parts[3]}, Extra: map[string]string{}}
			child.Year, _ = strconv.Atoi(year)
			if se > 0 {
				abs++
				child.Extra["absolute"] = strconv.Itoa(abs)
			}
			e.Children = append(e.Children, child)
		}
		if err := bt.add(ctx, metadb.Record{Kind: core.KindTV, ID: sr.id, Popularity: float64(sr.votes), Entity: &e}); err != nil {
			return err
		}
		if (i+1)%100 == 0 {
			if err := bt.flush(ctx); err != nil {
				return err
			}
		}
	}
	for _, r := range mostVoted(movies, s.MaxItems) {
		nMovies++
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
		s.Log.Info("imdb datasets imported", "movies", nMovies, "series", len(series), "removed", removed)
	}
	return db.SetState(ctx, "dataset", stamp)
}

// imdbNum is the number of an IMDb id ("tt0133093" → 133093).
func imdbNum(tconst string) (int32, bool) {
	if !strings.HasPrefix(tconst, "tt") {
		return 0, false
	}
	n, err := strconv.ParseInt(tconst[2:], 10, 32)
	return int32(n), err == nil
}

// scratchWriter batches writes to the scratch table.
type scratchWriter struct {
	db *metadb.DB
	kv [][2]string
}

func newScratchWriter(db *metadb.DB) *scratchWriter { return &scratchWriter{db: db} }

func (w *scratchWriter) add(ctx context.Context, k, v string) error {
	w.kv = append(w.kv, [2]string{k, v})
	if len(w.kv) >= 5000 {
		return w.flush(ctx)
	}
	return nil
}

func (w *scratchWriter) flush(ctx context.Context) error {
	if len(w.kv) == 0 {
		return nil
	}
	err := w.db.SetScratch(ctx, w.kv)
	w.kv = w.kv[:0]
	return err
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
