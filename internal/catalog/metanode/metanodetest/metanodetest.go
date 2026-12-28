// Package metanodetest fakes the dump sites the metanode sources read: MusicBrainz JSON
// dumps, Open Library dumps and recent changes, IMDb datasets and Wikidata SPARQL.
package metanodetest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ulikunitz/xz"
)

// Server serves the fake dumps under /mb, /ol, /imdb and /sparql. Fields can be changed
// between syncs (hold Mu).
type Server struct {
	*httptest.Server
	Mu sync.Mutex

	MBDump  string   // LATEST
	MBLines []string // mbdump/release-group lines

	OLDump    string   // dated works dump name
	OLAuthors []string // author dump lines (TSV)
	OLWorks   []string // works dump lines (TSV)
	OLChanges string   // recentchanges JSON for any day
	OLWorkAPI string   // /ol/works/OL1W.json (API answer for changed works)

	IMDbStamp   string // Last-Modified of the datasets
	IMDbRatings []string
	IMDbEpisode []string
	IMDbBasics  []string
	IMDbAkas    []string          // title.akas (nil = not served, as a mirror without it)
	Wikidata    map[string]string // property → CSV body

	Calls map[string]int
}

func gz(lines []string) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	for _, l := range lines {
		fmt.Fprintln(zw, l)
	}
	zw.Close()
	return buf.Bytes()
}

func tarXZ(name string, lines []string) []byte {
	var body bytes.Buffer
	for _, l := range lines {
		body.WriteString(l + "\n")
	}
	var buf bytes.Buffer
	xw, _ := xz.NewWriter(&buf)
	tw := tar.NewWriter(xw)
	tw.WriteHeader(&tar.Header{Name: "mbdump/README", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg})
	tw.Write([]byte("hi"))
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(body.Len()), Typeflag: tar.TypeReg})
	tw.Write(body.Bytes())
	tw.Close()
	xw.Close()
	return buf.Bytes()
}

// New starts a fake with one album, single, work, movie and series.
func New(t *testing.T) *Server {
	s := &Server{
		MBDump: "20261201-001001",
		MBLines: []string{
			`{"id":"rg-okc","title":"OK Computer","first-release-date":"1997-05-21","primary-type":"Album","artist-credit":[{"name":"Radiohead","artist":{"id":"a-rh","name":"Radiohead"}}],"rating":{"votes-count":50}}`,
			`{"id":"rg-creep","title":"Creep","first-release-date":"1992-09-21","primary-type":"Single","artist-credit":[{"name":"Radiohead","artist":{"id":"a-rh","name":"Radiohead"}}]}`,
			`{"id":"rg-kida","title":"Kid A","first-release-date":"2000-10-02","primary-type":"Album","artist-credit":[{"name":"Radiohead","artist":{"id":"a-rh","name":"Radiohead"}}],"rating":{"votes-count":40}}`,
		},
		OLDump:    "ol_dump_works_2026-11-30.txt.gz",
		OLAuthors: []string{"/type/author\t/authors/OL1A\t1\t2026-01-01T00:00:00\t" + `{"key":"/authors/OL1A","name":"Frank Herbert"}`},
		OLWorks: []string{
			"/type/work\t/works/OL1W\t3\t2026-01-01T00:00:00\t" + `{"key":"/works/OL1W","title":"Dune","covers":[123],"first_publish_date":"1965","authors":[{"author":{"key":"/authors/OL1A"}}]}`,
			"/type/work\t/works/OL2W\t1\t2026-01-01T00:00:00\t" + `{"key":"/works/OL2W","title":"Stub without cover"}`,
			"/type/redirect\t/works/OL3W\t1\t2026-01-01T00:00:00\t" + `{"key":"/works/OL3W"}`,
		},
		OLChanges: `[]`,
		IMDbStamp: "Tue, 01 Dec 2026 00:00:00 GMT",
		IMDbRatings: []string{"tconst\taverageRating\tnumVotes", "tt0133093\t8.7\t2000000", "tt0903747\t9.5\t2100000",
			"tt0000001\t5.0\t10", "tt9999999\t7.0\t5000"},
		IMDbEpisode: []string{"tconst\tparentTconst\tseasonNumber\tepisodeNumber",
			"tt0959621\ttt0903747\t1\t1", "tt0959622\ttt0903747\t1\t2", "tt1000000\ttt0903747\t\\N\t\\N"},
		IMDbBasics: []string{"tconst\ttitleType\tprimaryTitle\toriginalTitle\tisAdult\tstartYear\tendYear\truntimeMinutes\tgenres",
			"tt0133093\tmovie\tThe Matrix\tThe Matrix\t0\t1999\t\\N\t136\tAction,Sci-Fi",
			"tt0903747\ttvSeries\tBreaking Bad\tBreaking Bad\t0\t2008\t2013\t49\tCrime,Drama",
			"tt0959621\ttvEpisode\tPilot\tPilot\t0\t2008\t\\N\t58\tCrime",
			"tt0959622\ttvEpisode\tCat's in the Bag...\tCat's in the Bag...\t0\t2008\t\\N\t48\tCrime",
			"tt0000001\tmovie\tObscure\tObscure\t0\t1990\t\\N\t90\tDrama",
			"tt9999999\tmovie\tAdult\tAdult\t1\t2000\t\\N\t90\tAdult"},
		Wikidata: map[string]string{
			"P4947": "imdb,tmdb\ntt0133093,603\n",
			"P4983": "imdb,tmdb\ntt0903747,1396\n",
		},
		Calls: map[string]int{},
	}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	p := r.URL.Path
	s.Calls[p]++
	switch {
	case p == "/mb/LATEST":
		fmt.Fprintln(w, s.MBDump)
	case p == "/mb/"+s.MBDump+"/release-group.tar.xz":
		w.Write(tarXZ("mbdump/release-group", s.MBLines))
	case p == "/ol/ol_dump_works_latest.txt.gz":
		http.Redirect(w, r, "/ol/"+s.OLDump, http.StatusFound)
	case p == "/ol/"+s.OLDump:
		w.Write(gz(s.OLWorks))
	case p == "/ol/ol_dump_authors_latest.txt.gz":
		w.Write(gz(s.OLAuthors))
	case strings.HasPrefix(p, "/ol/recentchanges/"):
		fmt.Fprint(w, s.OLChanges)
	case p == "/ol/works/OL1W.json" && s.OLWorkAPI != "":
		fmt.Fprint(w, s.OLWorkAPI)
	case p == "/ol/authors/OL1A.json":
		fmt.Fprint(w, `{"name":"Frank Herbert"}`)
	case p == "/ol/search.json":
		fmt.Fprint(w, `{"docs":[{"key":"/works/OL1W","title":"Dune","first_publish_year":1965,"isbn":["9780441013593"]}]}`)
	case strings.HasPrefix(p, "/imdb/"):
		var lines []string
		switch strings.TrimPrefix(p, "/imdb/") {
		case "title.ratings.tsv.gz":
			lines = s.IMDbRatings
		case "title.episode.tsv.gz":
			lines = s.IMDbEpisode
		case "title.basics.tsv.gz":
			lines = s.IMDbBasics
		case "title.akas.tsv.gz":
			if s.IMDbAkas == nil {
				http.NotFound(w, r)
				return
			}
			lines = s.IMDbAkas
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Last-Modified", s.IMDbStamp)
		w.Write(gz(lines))
	case p == "/sparql":
		q := r.URL.Query().Get("query")
		for prop, body := range s.Wikidata {
			if strings.Contains(q, "wdt:"+prop+" ") {
				w.Header().Set("Content-Type", "text/csv")
				fmt.Fprint(w, body)
				return
			}
		}
		w.WriteHeader(400)
	default:
		http.NotFound(w, r)
	}
}
