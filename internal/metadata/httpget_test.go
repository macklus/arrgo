package metadata

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type mapCache map[string][]byte

func (m mapCache) Get(_ context.Context, k string) ([]byte, bool) { b, ok := m[k]; return b, ok }
func (m mapCache) Put(_ context.Context, k string, b []byte, _ time.Duration) error {
	m[k] = b
	return nil
}

// An error reported in a 200 body (GraphQL "errors") is returned and never cached.
func TestCheckKeepsErrorsOutOfTheCache(t *testing.T) {
	body := `{"errors":[{"message":"bad token"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer x" {
			w.WriteHeader(http.StatusUnauthorized)
		}
		io.WriteString(w, body)
	}))
	defer srv.Close()
	cache := mapCache{}
	g := &JSONGetter{Name: "t", Cache: cache, Auth: func(r *http.Request) { r.Header.Set("Authorization", "Bearer x") },
		Check: func(b []byte) error {
			if strings.Contains(string(b), `"errors"`) {
				return errors.New("graphql error")
			}
			return nil
		}}
	var out map[string]any
	if err := g.Post(context.Background(), srv.URL, map[string]string{"query": "q"}, time.Hour, &out); err == nil || len(cache) != 0 {
		t.Fatalf("err=%v cached=%d", err, len(cache))
	}
	body = `{"data":{"ok":true}}`
	if err := g.Post(context.Background(), srv.URL, map[string]string{"query": "q"}, time.Hour, &out); err != nil || len(cache) != 1 {
		t.Fatalf("err=%v cached=%d", err, len(cache))
	}
}
