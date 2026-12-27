package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestTooLargeIsAnErrorNotACut(t *testing.T) {
	old := maxBody
	maxBody = 10
	defer func() { maxBody = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("0123456789ABC"))
	}))
	defer srv.Close()
	c := &Client{Plain: http.DefaultClient}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/x?apikey=SECRET", nil)
	_, err := c.Do(context.Background(), req)
	if !errors.Is(err, ErrTooLarge) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("err %v", err)
	}
	// Stream hands over the whole body, with the stored session.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ck, _ := r.Cookie("cf_clearance")
		if ck == nil || ck.Value != "ok" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(strings.Repeat("x", 100)))
	}))
	defer srv2.Close()
	host := strings.TrimPrefix(srv2.URL, "http://")
	host = host[:strings.IndexByte(host, ':')]
	sess := &memSessions{m: map[string]Session{host: {Cookies: []Cookie{{Name: "cf_clearance", Value: "ok"}}, Expires: time.Now().Add(time.Hour)}}}
	c = &Client{Plain: http.DefaultClient, Sessions: sess}
	req, _ = http.NewRequest(http.MethodGet, srv2.URL, nil)
	resp, err := c.Stream(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(b) != 100 {
		t.Fatalf("stream %d %d", resp.StatusCode, len(b))
	}
}

func TestRedact(t *testing.T) {
	for _, in := range []string{
		"http://sab:8080/api?apikey=SECRET&mode=queue",
		"https://api.telegram.org/bot123:SECRET/sendMessage",
		"http://user:SECRET@host/path",
	} {
		if got := Redact(in); strings.Contains(got, "SECRET") || !strings.Contains(got, "%2A%2A%2A") {
			t.Errorf("Redact(%q) = %q", in, got)
		}
	}
	_, err := http.Get("http://127.0.0.1:1/api?apikey=SECRET")
	if err == nil || strings.Contains(RedactErr(err).Error(), "SECRET") {
		t.Fatalf("RedactErr: %v", err)
	}
}

func TestLinkOK(t *testing.T) {
	for _, c := range []struct {
		link, source string
		want         bool
	}{
		{"magnet:?xt=urn:btih:abc", "https://tracker.example", true},
		{"torrent+https://tracker.example/dl/1.torrent", "https://tracker.example/api", true},
		{"torrent+https://cdn.other.example/1.torrent", "https://tracker.example/api", true},
		{"torrent+http://192.168.1.1/admin", "https://tracker.example/api", false},
		{"http://localhost:8080/api/v2/app/shutdown", "https://site.example", false},
		{"ytdl+http://router/cgi-bin/x", "https://site.example", false},
		{"http://100.100.1.1/x", "https://site.example", false},
		{"file:///config/db/app.db", "https://site.example", false},
		{"torrent+http://jackett:9117/dl/x", "http://jackett:9117/api", true},      // its own host
		{"torrent+http://192.168.1.10:9117/dl/x", "http://jackett:9117/api", true}, // a local indexer is trusted
		{"nzb+http://[::1]/x", "https://indexer.example", false},
	} {
		if got := LinkOK(c.link, c.source); got != c.want {
			t.Errorf("LinkOK(%q, %q) = %v", c.link, c.source, got)
		}
	}
}
