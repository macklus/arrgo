package metanode

import (
	"container/heap"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/macklus/arrgo/internal/metadata/metadb"
)

// userAgent identifies arrgo to dump servers and Wikidata without personal data.
const userAgent = "arrgo/1 ( https://github.com/macklus/arrgo )"

// open GETs a URL and checks the status. Dumps are large: the context bounds the time.
func open(ctx context.Context, client *http.Client, url string, header ...string) (*http.Response, error) {
	return do(ctx, client, http.MethodGet, url, header...)
}

// head asks for a URL's headers (and final location after redirects) without its body.
func head(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	resp, err := do(ctx, client, http.MethodHead, url)
	if err == nil {
		resp.Body.Close()
	}
	return resp, err
}

func do(ctx context.Context, client *http.Client, method, url string, header ...string) (*http.Response, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("%s %s: HTTP %d", method, url, resp.StatusCode)
	}
	return resp, nil
}

// batcher stores records in transactions of 1000.
type batcher struct {
	db   *metadb.DB
	at   time.Time
	recs []metadb.Record
	n    int
}

func newBatcher(db *metadb.DB, at time.Time) *batcher { return &batcher{db: db, at: at} }

func (b *batcher) add(ctx context.Context, r metadb.Record) error {
	b.recs = append(b.recs, r)
	b.n++
	if len(b.recs) >= 1000 {
		return b.flush(ctx)
	}
	return nil
}

func (b *batcher) flush(ctx context.Context) error {
	if len(b.recs) == 0 {
		return nil
	}
	err := b.db.PutAt(ctx, b.recs, b.at)
	clear(b.recs) // drop the written entities, not only the slice length
	b.recs = b.recs[:0]
	return err
}

// topN keeps the n most popular records (n = 0: keep everything).
type topN struct {
	n    int
	recs recHeap
}

func (t *topN) add(r metadb.Record) {
	if t.n <= 0 || len(t.recs) < t.n {
		heap.Push(&t.recs, r)
		return
	}
	if r.Popularity > t.recs[0].Popularity {
		t.recs[0] = r
		heap.Fix(&t.recs, 0)
	}
}

type recHeap []metadb.Record

func (h recHeap) Len() int           { return len(h) }
func (h recHeap) Less(i, j int) bool { return h[i].Popularity < h[j].Popularity }
func (h recHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *recHeap) Push(x any)        { *h = append(*h, x.(metadb.Record)) }
func (h *recHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
