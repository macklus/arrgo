package fetch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFallbackToSolver(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "cloudflare")
		w.WriteHeader(403)
		io.WriteString(w, "<title>Just a moment...</title>")
	}))
	defer site.Close()
	solver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req solverReq
		json.NewDecoder(r.Body).Decode(&req)
		io.WriteString(w, `{"status":"ok","solution":{"status":200,"response":"OK:`+req.URL+`"}}`)
	}))
	defer solver.Close()

	c := &Client{Solver: &Solver{URL: solver.URL}}
	req, _ := http.NewRequest(http.MethodGet, site.URL+"/rss", nil)
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(b) != "OK:"+site.URL+"/rss" {
		t.Fatalf("got %d %q", resp.StatusCode, b)
	}
}
