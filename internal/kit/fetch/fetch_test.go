package fetch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type memSessions struct {
	mu sync.Mutex
	m  map[string]Session
}

func (s *memSessions) Load(_ context.Context, d string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[d]
	return v, ok
}
func (s *memSessions) Save(_ context.Context, d string, v Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[d] = v
	return nil
}

// cfSite challenges every request that lacks the clearance cookie and the solver's user agent.
func cfSite(t *testing.T) (*httptest.Server, *int) {
	hits := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if c, err := r.Cookie("cf_clearance"); err == nil && c.Value == "ok" && r.UserAgent() == "SolverBrowser/1.0" {
			io.WriteString(w, "<rss>feed</rss>")
			return
		}
		w.Header().Set("Server", "cloudflare")
		w.WriteHeader(403)
		io.WriteString(w, "<title>Just a moment...</title>")
	})), &hits
}

func TestSolverCookiesAreReused(t *testing.T) {
	site, _ := cfSite(t)
	defer site.Close()
	solves := 0
	solver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		solves++
		var req solverReq
		json.NewDecoder(r.Body).Decode(&req)
		io.WriteString(w, `{"status":"ok","solution":{"status":200,"response":"<html><pre>wrapped</pre></html>",
			"userAgent":"SolverBrowser/1.0","cookies":[{"name":"cf_clearance","value":"ok"}]}}`)
	}))
	defer solver.Close()
	sess := &memSessions{m: map[string]Session{}}
	c := &Client{Solver: &Solver{URL: solver.URL}, Sessions: sess}
	for i := 0; i < 3; i++ {
		req, _ := http.NewRequest(http.MethodGet, site.URL+"/rss", nil)
		resp, err := c.Do(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 || string(b) != "<rss>feed</rss>" {
			t.Fatalf("attempt %d: %d %q", i, resp.StatusCode, b)
		}
	}
	if solves != 1 {
		t.Fatalf("the solver should run once, ran %d times", solves)
	}
	if s, ok := sess.Load(context.Background(), "127.0.0.1"); !ok || s.UserAgent != "SolverBrowser/1.0" || !s.Expires.After(time.Now()) {
		t.Fatalf("session %+v", s)
	}
}

func TestFallbackToSolverBody(t *testing.T) {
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

func TestNoChallengeNoSolver(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != DefaultUserAgent {
			t.Errorf("user agent %q", r.UserAgent())
		}
		io.WriteString(w, "plain")
	}))
	defer site.Close()
	c := &Client{}
	req, _ := http.NewRequest(http.MethodGet, site.URL, nil)
	resp, err := c.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if string(b) != "plain" {
		t.Fatalf("%q", b)
	}
}

func TestBrowserClient(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Test", "yes")
		io.WriteString(w, "hello "+r.Header.Get("X-Req"))
	}))
	defer site.Close()
	b, err := NewBrowser(10)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, site.URL, nil)
	req.Header.Set("X-Req", "there")
	resp, err := b.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "hello there" || resp.Header.Get("X-Test") != "yes" {
		t.Fatalf("%q %v", body, resp.Header)
	}
}
