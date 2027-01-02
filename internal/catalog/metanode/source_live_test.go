package metanode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/providers/anilist"
	"github.com/macklus/arrgo/internal/core"
)

// The AniList copy reads every page by id (the ids after the last one read, as AniList
// refuses plain pages past 5,000 results) until hasNextPage is false, waits and retries a
// page AniList refuses for its rate limit, keeps films and series apart, and an empty listing
// fails without emptying the copy.
func TestAniListSource(t *testing.T) {
	old := limitPause
	limitPause = 0
	defer func() { limitPause = old }()
	empty, limited := false, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables struct {
				After int `json:"after"`
			} `json:"variables"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		if empty {
			io.WriteString(w, `{"data":{"Page":{"pageInfo":{"hasNextPage":false},"media":[]}}}`)
			return
		}
		if body.Variables.After == 1 && limited == 0 {
			limited++
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		id, format, more := body.Variables.After+1, "TV", true
		if id == 2 {
			format, more = "MOVIE", false
		}
		fmt.Fprintf(w, `{"data":{"Page":{"pageInfo":{"hasNextPage":%v},"media":[{"id":%d,"format":%q,"popularity":%d,
			"title":{"romaji":"Anime %d"},"startDate":{"year":2020}}]}}}`, more, id, format, 100*id, id)
	}))
	defer srv.Close()
	ctx := context.Background()
	db, err := metadb.Open(ctx, filepath.Join(t.TempDir(), "meta-anilist.db"), "anilist", []core.MediaKind{core.KindTV, core.KindMovie})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	src := &AniListSource{API: anilist.New(srv.URL, nil, nil)}
	src.API.G.Interval = 0
	if err := src.Sync(ctx, db, time.Now()); err != nil || limited != 1 {
		t.Fatalf("sync: %v (rate limited %d times)", err, limited)
	}
	if n := db.Count(ctx); n[core.KindTV] != 1 || n[core.KindMovie] != 1 {
		t.Fatalf("counts: %v", n)
	}
	if e, err := db.Get(ctx, core.KindMovie, "2"); err != nil || e.Title != "Anime 2" || e.IDs["anilist"] != "2" {
		t.Fatalf("film: %v %+v", err, e)
	}
	empty = true
	if err := src.Sync(ctx, db, time.Now()); err == nil || db.Count(ctx)[core.KindTV] != 1 {
		t.Fatalf("an empty listing emptied the copy: %v", err)
	}
}
