package metanode

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestProgressFraction(t *testing.T) {
	for _, c := range []struct {
		p    Progress
		want float64
	}{
		{Progress{Stage: 1, Stages: 4, Done: 50, Total: 100}, 0.125},
		{Progress{Stage: 3, Stages: 4, Done: 100, Total: 100}, 0.75},
		{Progress{Done: 30, Total: 60}, 0.5},
		{Progress{Done: 3000}, -1},
	} {
		if got := c.p.Fraction(); got != c.want {
			t.Errorf("%+v: %v, want %v", c.p, got, c.want)
		}
	}
}

// Dumps report how much of them was read.
func TestDumpReadProgress(t *testing.T) {
	body := strings.Repeat("x", 3<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		io.WriteString(w, body)
	}))
	defer srv.Close()
	var last Progress
	ctx := WithProgress(context.Background(), func(p Progress) { last = p })
	stage(ctx, 2, 3, "dump.gz")
	resp, err := open(ctx, srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if last.Stage != 2 || last.Label != "dump.gz" || last.Done != int64(len(body)) || last.Total != int64(len(body)) {
		t.Fatalf("progress %+v", last)
	}
}
