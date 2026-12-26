package metanode

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/kit/fetch"
	"github.com/macklus/arrgo/internal/kit/load"
)

// userAgent identifies arrgo to dump servers and Wikidata without personal data.
const userAgent = "arrgo/1 ( https://github.com/macklus/arrgo )"

// Dump servers (Internet Archive for Open Library above all) reset connections now and
// then, and a dump takes from minutes to hours to read: requests are retried, and a body cut
// short is resumed with a Range request where it stopped.
var (
	retryAttempts = 6               // tries of a request before giving up
	retryWait     = 5 * time.Second // first wait between tries, doubled each time
	resumeMax     = 20              // times a body may be resumed
)

// open GETs a URL and checks the status. Dumps are large: the context bounds the time. The
// body resumes by itself when the connection breaks.
func open(ctx context.Context, client *http.Client, url string, header ...string) (*http.Response, error) {
	resp, err := do(ctx, client, http.MethodGet, url, header...)
	if err != nil {
		return nil, err
	}
	resp.Body = &resumable{ctx: ctx, client: client, resp: resp, body: resp.Body, header: header, size: resp.ContentLength}
	return resp, nil
}

// head asks for a URL's headers (and final location after redirects) without its body. Some
// servers drop HEAD requests: a GET whose body is closed at once answers the same.
func head(ctx context.Context, client *http.Client, url string) (*http.Response, error) {
	resp, err := do(ctx, client, http.MethodHead, url)
	if err != nil && ctx.Err() == nil {
		resp, err = do(ctx, client, http.MethodGet, url)
	}
	if err == nil {
		resp.Body.Close()
	}
	return resp, err
}

// do sends a request, retrying network errors, 429 and 5xx answers.
func do(ctx context.Context, client *http.Client, method, url string, header ...string) (*http.Response, error) {
	var err error
	wait := retryWait
	for attempt := 1; ; attempt++ {
		var resp *http.Response
		var retry bool
		resp, retry, err = doOnce(ctx, client, method, url, header...)
		if err == nil || !retry || attempt >= retryAttempts || ctx.Err() != nil {
			return resp, err
		}
		slog.Default().Warn("dump request failed, retrying", "url", url, "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		wait *= 2
	}
}

func doOnce(ctx context.Context, client *http.Client, method, url string, header ...string) (*http.Response, bool, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", userAgent)
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := client.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		return nil, retry, fmt.Errorf("%s %s: HTTP %d", method, url, resp.StatusCode)
	}
	return resp, false, nil
}

// resumable is a response body that, when the connection breaks, asks for the rest of the
// same file (final URL, If-Range on its ETag or date) and goes on reading.
type resumable struct {
	ctx     context.Context
	client  *http.Client
	resp    *http.Response
	body    io.ReadCloser
	header  []string
	n       int64
	resumes int
	size    int64 // Content-Length (-1 unknown): dumps report how much of them was read
	shown   int64 // bytes read when the progress was last reported
}

func (r *resumable) Read(p []byte) (int, error) {
	for {
		k, err := r.body.Read(p)
		r.n += int64(k)
		if r.size >= 1<<20 && (r.n-r.shown >= 1<<20 || r.n == r.size) {
			r.shown = r.n
			advance(r.ctx, r.n, r.size)
		}
		if err == nil || errors.Is(err, io.EOF) || k > 0 {
			if errors.Is(err, io.EOF) || err == nil {
				return k, err
			}
			return k, nil // report the bytes now, the error comes back on the next read
		}
		if r.ctx.Err() != nil || r.resumes >= resumeMax || r.resp.Header.Get("Accept-Ranges") == "none" {
			return 0, err
		}
		r.resumes++
		slog.Default().Warn("dump download interrupted, resuming", "url", r.resp.Request.URL.String(), "at", r.n, "err", err)
		if rerr := r.resume(); rerr != nil {
			return 0, fmt.Errorf("%w (resume failed: %v)", err, rerr)
		}
	}
}

func (r *resumable) resume() error {
	r.body.Close()
	h := append([]string{}, r.header...)
	h = append(h, "Range", fmt.Sprintf("bytes=%d-", r.n))
	if v := r.resp.Header.Get("ETag"); v != "" && !strings.HasPrefix(v, "W/") {
		h = append(h, "If-Range", v)
	} else if v := r.resp.Header.Get("Last-Modified"); v != "" {
		h = append(h, "If-Range", v)
	}
	resp, err := do(r.ctx, r.client, http.MethodGet, r.resp.Request.URL.String(), h...)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close() // the file changed, or the server ignores ranges
		return fmt.Errorf("the server cannot resume (HTTP %d)", resp.StatusCode)
	}
	r.body = resp.Body
	return nil
}

func (r *resumable) Close() error { return r.body.Close() }

// batcher stores records in transactions of 1000.
type batcher struct {
	db   *metadb.DB
	at   time.Time
	recs []metadb.Record
	n    int
	// limitN is the record limit (debug mode), read again at limitAt + 1 s.
	limitN  int
	limitAt time.Time
}

func newBatcher(db *metadb.DB, at time.Time) *batcher { return &batcher{db: db, at: at} }

// ErrLimit stops a sync that reached the limit set with WithLimit (debug mode). Node.Sync
// takes it as a finished sync.
var ErrLimit = errors.New("item limit reached")

type limitKey struct{}

// WithLimit makes the syncs run with ctx stop after limit() records (0 = no limit): the
// debug mode indexes a few titles of each catalog in seconds. limit is asked at every record,
// so turning the debug mode on also stops the syncs already running.
func WithLimit(ctx context.Context, limit func() int) context.Context {
	if limit == nil {
		return ctx
	}
	return context.WithValue(ctx, limitKey{}, limit)
}

// limit returns the record limit of ctx, read again at most once a second (it is a setting).
func (b *batcher) limit(ctx context.Context) int {
	fn, _ := ctx.Value(limitKey{}).(func() int)
	if fn == nil {
		return 0
	}
	if now := time.Now(); b.limitAt.IsZero() || now.Sub(b.limitAt) >= time.Second {
		b.limitN, b.limitAt = fn(), now
	}
	return b.limitN
}

func (b *batcher) add(ctx context.Context, r metadb.Record) error {
	if l := b.limit(ctx); l > 0 && b.n >= l {
		if err := b.flush(ctx); err != nil {
			return err
		}
		return ErrLimit
	}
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
	// Each batch waits while the machine is busy (see load.Guard).
	if err := load.WaitCtx(ctx); err != nil {
		return err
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

// eachParallel runs fn on every item, n at a time, and hands each result to handle in the
// caller's goroutine (in the order they finish), so the meta DB keeps a single writer. An
// error from handle stops it and is returned.
func eachParallel[I, R any](ctx context.Context, n int, items []I, fn func(context.Context, I) R, handle func(I, R) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type done struct {
		item I
		res  R
	}
	jobs := make(chan I)
	results := make(chan done, n)
	go func() {
		defer close(jobs)
		for _, it := range items {
			select {
			case jobs <- it:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for range max(1, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				r := fn(ctx, it)
				select {
				case results <- done{it, r}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(results) }()
	var failed error
	for d := range results {
		if failed != nil {
			continue
		}
		if err := handle(d.item, d.res); err != nil {
			failed = err
			cancel()
		}
	}
	if failed != nil {
		return failed
	}
	return ctx.Err()
}
