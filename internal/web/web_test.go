package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/auth"
	"github.com/macklus/arrgo/internal/store"
)

// testServer starts the web app over a temporary app.db.
func testServer(t *testing.T) (*httptest.Server, store.App) {
	t.Helper()
	db, err := store.OpenMigrated(context.Background(), filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	a := store.App{DB: db}
	s := New(Options{App: a, Version: "test", Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	return ts, a
}

// browser is a cookie-keeping client that does not follow redirects.
type browser struct {
	t    *testing.T
	base string
	c    *http.Client
}

func newBrowser(t *testing.T, base string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, base: base, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

func (b *browser) get(path string) (*http.Response, string) {
	b.t.Helper()
	resp, err := b.c.Get(b.base + path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

var csrfRe = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

// csrf loads a page and returns the CSRF token of its form.
func (b *browser) csrf(path string) string {
	b.t.Helper()
	_, body := b.get(path)
	m := csrfRe.FindStringSubmatch(body)
	if m == nil {
		b.t.Fatalf("no csrf token in %s", path)
	}
	return m[1]
}

func (b *browser) post(path string, form url.Values) (*http.Response, string) {
	b.t.Helper()
	resp, err := b.c.PostForm(b.base+path, form)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

// login logs in through the form.
func (b *browser) login(user, pw string) {
	b.t.Helper()
	tok := b.csrf("/login")
	resp, _ := b.post("/login", url.Values{"_csrf": {tok}, "username": {user}, "password": {pw}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		b.t.Fatalf("login %s: %d %s", user, resp.StatusCode, resp.Header.Get("Location"))
	}
}

func createUser(t *testing.T, a store.App, name, pw, role string) int64 {
	t.Helper()
	h, _ := auth.HashPassword(pw)
	id, err := a.CreateUser(context.Background(), name, h, role)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSetupLoginHome(t *testing.T) {
	ts, _ := testServer(t)
	b := newBrowser(t, ts.URL)

	// Without users everything goes to /setup.
	if resp, _ := b.get("/"); resp.Header.Get("Location") != "/setup" {
		t.Fatalf("/ without users → %q", resp.Header.Get("Location"))
	}
	tok := b.csrf("/setup")
	if resp, _ := b.post("/setup", url.Values{"_csrf": {tok}, "username": {"admin"}, "password": {"short"}}); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("short password accepted: %d", resp.StatusCode)
	}
	resp, _ := b.post("/setup", url.Values{"_csrf": {tok}, "username": {"admin"}, "password": {"correct horse battery"}})
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		t.Fatalf("setup: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp, body := b.get("/"); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Signed in as") {
		t.Fatalf("home after setup: %d", resp.StatusCode)
	}
	// /setup is closed once a user exists.
	if resp, _ := b.get("/setup"); resp.Header.Get("Location") != "/login" {
		t.Fatal("setup should redirect to login once there are users")
	}

	// Log out and back in.
	tok = b.csrf("/")
	if resp, _ := b.post("/logout", url.Values{"_csrf": {tok}}); resp.Header.Get("Location") != "/login" {
		t.Fatal("logout should go to /login")
	}
	if resp, _ := b.get("/"); resp.Header.Get("Location") != "/login" {
		t.Fatal("home after logout should redirect to /login")
	}
	tok = b.csrf("/login")
	if resp, _ := b.post("/login", url.Values{"_csrf": {tok}, "username": {"admin"}, "password": {"wrong password"}}); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", resp.StatusCode)
	}
	b.login("admin", "correct horse battery")
	if resp, _ := b.get("/settings"); resp.StatusCode != http.StatusOK {
		t.Fatalf("admin /settings: %d", resp.StatusCode)
	}
}

func TestCSRFRejectsPostWithoutToken(t *testing.T) {
	ts, _ := testServer(t)
	b := newBrowser(t, ts.URL)
	b.get("/setup") // gets the CSRF cookie
	resp, _ := b.post("/setup", url.Values{"username": {"admin"}, "password": {"correct horse battery"}})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without token: %d", resp.StatusCode)
	}
	resp, _ = b.post("/setup", url.Values{"_csrf": {"forged"}, "username": {"admin"}, "password": {"correct horse battery"}})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST with forged token: %d", resp.StatusCode)
	}
}

func TestViewerCannotOpenSettings(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "correct horse battery", "admin")
	createUser(t, a, "viewer", "viewer password", "viewer")
	b := newBrowser(t, ts.URL)
	b.login("viewer", "viewer password")
	if resp, _ := b.get("/"); resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer home: %d", resp.StatusCode)
	}
	if resp, _ := b.get("/settings"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer /settings: %d", resp.StatusCode)
	}
}

func TestAPIToken(t *testing.T) {
	ts, a := testServer(t)
	uid := createUser(t, a, "admin", "correct horse battery", "admin")

	resp, err := http.Get(ts.URL + "/api/v1/me")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("API without token: %d", resp.StatusCode)
	}
	tok, hash, _ := auth.NewAPIToken()
	a.CreateToken(context.Background(), uid, "test", hash)
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/me", nil)
	req.Header.Set("X-Api-Key", tok)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"username":"admin"`) {
		t.Fatalf("API with token: %d %s", resp.StatusCode, body)
	}
	// Health is public.
	resp, _ = http.Get(ts.URL + "/api/v1/health")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health: %d", resp.StatusCode)
	}
}
