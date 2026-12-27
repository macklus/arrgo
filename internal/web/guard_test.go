package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestHostAllowed(t *testing.T) {
	s := &Server{allowedHosts: allowedHostList("https://arrgo.example.org/", []string{"media.example.net"})}
	for host, want := range map[string]bool{
		"192.168.1.10:7890": true, "[::1]:7890": true, "localhost:7890": true, "nas:7890": true,
		"nas.local": true, "arrgo.lan": true, "box.home.arpa": true, "arrgo.example.org": true,
		"media.example.net:443": true, "evil.example": false, "rebind.attacker.com:7890": false,
	} {
		if got := s.hostAllowed(host); got != want {
			t.Errorf("hostAllowed(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestIPExtractorTrustsOnlyConfiguredProxies(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.168.1.20:5555"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if ip := ipExtractor(nil)(req); ip != "192.168.1.20" {
		t.Fatalf("no proxies: %s", ip)
	}
	if ip := ipExtractor([]string{"10.0.0.0/8"})(req); ip != "192.168.1.20" {
		t.Fatalf("untrusted peer: %s", ip)
	}
	if ip := ipExtractor([]string{"192.168.1.20"})(req); ip != "1.2.3.4" {
		t.Fatalf("trusted proxy: %s", ip)
	}
}

func TestLimiterAttemptCountsBeforeCheck(t *testing.T) {
	l := NewLoginLimiter(3, time.Minute)
	for i := 0; i < 3; i++ {
		if blocked, _ := l.Attempt("1.1.1.1"); blocked {
			t.Fatalf("blocked at attempt %d", i+1)
		}
	}
	if blocked, _ := l.Attempt("1.1.1.1"); !blocked {
		t.Fatal("fourth attempt not blocked")
	}
	l.Reset("1.1.1.1")
	if blocked, _ := l.Attempt("1.1.1.1"); blocked {
		t.Fatal("blocked after reset")
	}
}

func TestLocalIP(t *testing.T) {
	for ip, want := range map[string]bool{"127.0.0.1": true, "10.1.2.3": true, "192.168.0.5": true, "fe80::1": true, "8.8.8.8": false, "": false} {
		if localIP(ip) != want {
			t.Errorf("localIP(%q) != %v", ip, want)
		}
	}
}

// headerBrowser adds headers to every request (a reverse proxy in front of arrgo).
type headerRT struct {
	h  http.Header
	rt http.RoundTripper
}

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	for k, v := range h.h {
		r.Header[k] = v
	}
	return h.rt.RoundTrip(r)
}

func proxied(b *browser, h http.Header) *browser {
	b.c.Transport = headerRT{h: h, rt: http.DefaultTransport}
	return b
}

// Behind a reverse proxy that is not trusted every client looks local: the setup then asks
// for the code written in the log, and a wrong one is counted like a failed login.
func TestSetupThroughAProxyNeedsTheCode(t *testing.T) {
	a := testDB(t)
	srv := New(Options{App: a, Version: "test", Log: quietLog()})
	ts := newTS(t, srv)
	b := proxied(newBrowser(t, ts.URL), http.Header{"X-Forwarded-For": {"203.0.113.7"}})
	resp, body := b.get("/setup")
	if resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "Setup code") {
		t.Fatalf("setup through a proxy: %d", resp.StatusCode)
	}
	tok := csrfRe.FindStringSubmatch(body)[1]
	if resp, _ := b.post("/setup", url.Values{"_csrf": {tok}, "require_login": {"on"}, "username": {"evil"}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("setup post without the code: %d", resp.StatusCode)
	}
	if resp, body := b.post("/setup/code", url.Values{"_csrf": {tok}, "code": {"AAAA-BBBB-CCCC"}}); resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "not the code") {
		t.Fatalf("wrong code: %d", resp.StatusCode)
	}
	code := strings.ToLower(strings.ReplaceAll(srv.setupCode, "-", " ")) // typed loosely
	if resp, _ := b.post("/setup/code", url.Values{"_csrf": {tok}, "code": {code}}); resp.Header.Get("Location") != "/setup" {
		t.Fatalf("right code: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp, _ := b.get("/setup"); resp.StatusCode != http.StatusOK {
		t.Fatalf("setup after the code: %d", resp.StatusCode)
	}
	// Directly from the local network: no code.
	if resp, _ := newBrowser(t, ts.URL).get("/setup"); resp.StatusCode != http.StatusOK {
		t.Fatalf("local setup: %d", resp.StatusCode)
	}
}

// Without login, arrgo answers only the local network reached directly: not a client outside
// (through a trusted proxy) nor anyone behind an untrusted proxy.
func TestOpenAccessOnlyFromTheLocalNetwork(t *testing.T) {
	a := testDB(t)
	ctx := context.Background()
	a.SetSetting(ctx, SettingAuthMode, AuthOpen)
	a.SetSetting(ctx, SettingSetupStep, stepDone)
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), TrustedProxies: []string{"127.0.0.1"}}))
	if resp, _ := newBrowser(t, ts.URL).get("/"); resp.StatusCode != http.StatusOK {
		t.Fatalf("local: %d", resp.StatusCode)
	}
	outside := proxied(newBrowser(t, ts.URL), http.Header{"X-Forwarded-For": {"203.0.113.7"}})
	if resp, body := outside.get("/"); resp.StatusCode != http.StatusForbidden || !strings.Contains(body, "only answers your local network") {
		t.Fatalf("outside: %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/profiles", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("API from outside: %v %v", resp.StatusCode, err)
	}

	ts2 := newTS(t, New(Options{App: a, Version: "test", Log: quietLog()})) // no trusted proxy
	if resp, _ := proxied(newBrowser(t, ts2.URL), http.Header{"X-Real-Ip": {"192.168.1.5"}}).get("/"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("behind an untrusted proxy: %d", resp.StatusCode)
	}
}

// Failed logins are also counted per username (behind a proxy every client may share one
// address).
func TestLoginLimitPerUser(t *testing.T) {
	a := testDB(t)
	createUser(t, a, "boss", "boss password!", "admin")
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog(), Limiter: NewLoginLimiter(1000, time.Minute)}))
	for i := 0; i < 21; i++ {
		b := newBrowser(t, ts.URL)
		tok := b.csrf("/login")
		resp, _ := b.post("/login", url.Values{"_csrf": {tok}, "username": {"Boss"}, "password": {"wrong"}})
		want := http.StatusUnauthorized
		if i == 20 {
			want = http.StatusTooManyRequests
		}
		if resp.StatusCode != want {
			t.Fatalf("attempt %d: %d", i+1, resp.StatusCode)
		}
	}
}

// Only an administrator may send a large pack: anyone else is cut at the small limit before
// the body is read (and spooled to disk by the form parser).
func TestLargeUploadOnlyForAdmins(t *testing.T) {
	a := testDB(t)
	createUser(t, a, "boss", "boss password!", "admin")
	ts := newTS(t, New(Options{App: a, Version: "test", Log: quietLog()}))
	body := strings.NewReader(strings.Repeat("x", 6<<20))
	resp, err := http.Post(ts.URL+"/settings/packs/import", "application/octet-stream", body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("anonymous 6 MB upload: %d", resp.StatusCode)
	}
	b := newBrowser(t, ts.URL)
	b.login("boss", "boss password!")
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/settings/packs/import", strings.NewReader(strings.Repeat("x", 6<<20)))
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err = b.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		t.Fatal("an administrator's upload was cut")
	}
}
