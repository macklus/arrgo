package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
)

// testDB opens a migrated app.db in a temporary folder.
func testDB(t *testing.T) store.App {
	t.Helper()
	db, err := store.OpenMigrated(context.Background(), filepath.Join(t.TempDir(), "app.db"), "app")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return store.App{DB: db}
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newTS(t *testing.T, h http.Handler) *httptest.Server {
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func strconvI(n int64) string { return strconv.FormatInt(n, 10) }

// testServer starts the web app over a temporary app.db.
func testServer(t *testing.T) (*httptest.Server, store.App) {
	t.Helper()
	a := testDB(t)
	return newTS(t, New(Options{App: a, Version: "test", Log: quietLog()})), a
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
	ts, a := testServer(t)
	b := newBrowser(t, ts.URL)

	// On the first start everything goes to the setup.
	for _, path := range []string{"/", "/movies", "/login"} {
		if resp, _ := b.get(path); resp.Header.Get("Location") != "/setup" {
			t.Fatalf("%s before setup → %q", path, resp.Header.Get("Location"))
		}
	}
	tok := b.csrf("/setup")
	login := url.Values{"_csrf": {tok}, "require_login": {"on"}, "username": {"admin"}, "password": {"correct horse battery"}}
	short := url.Values{"_csrf": {tok}, "require_login": {"on"}, "username": {"admin"}, "password": {"short"}, "confirm": {"short"}}
	if resp, body := b.post("/setup", short); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "10 characters") {
		t.Fatalf("short password accepted: %d", resp.StatusCode)
	}
	login.Set("confirm", "something else")
	if resp, body := b.post("/setup", login); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "do not match") {
		t.Fatalf("mismatched confirmation accepted: %d", resp.StatusCode)
	}
	login.Set("confirm", "correct horse battery")
	resp, _ := b.post("/setup", login)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/setup/language" {
		t.Fatalf("setup: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if a.Setting(context.Background(), SettingAuthMode, "") != AuthUsers {
		t.Fatal("login mode not stored")
	}
	// Step 2: the library language and what to force to it.
	if resp, body := b.get("/setup/language"); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Force my library to be in this language") ||
		!strings.Contains(body, "Coming soon") || !strings.Contains(body, `value="all" disabled`) {
		t.Fatalf("language step: %d", resp.StatusCode)
	}
	if resp, _ := b.post("/setup/language", url.Values{"_csrf": {tok}, "language": {"xx-XX"}}); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown language accepted: %d", resp.StatusCode)
	}
	if resp, _ := b.post("/setup/language", url.Values{"_csrf": {tok}, "language": {"es-ES"}, "force_language": {"all"}}); resp.Header.Get("Location") != "/setup/catalogs" {
		t.Fatalf("language → %q", resp.Header.Get("Location"))
	}
	// Step 3: local catalogs (this server has none, so the step goes straight on).
	if resp, _ := b.get("/setup/catalogs"); resp.Header.Get("Location") != "/setup/library" {
		t.Fatalf("catalogs step without catalogs → %q", resp.Header.Get("Location"))
	}
	if a.Setting(context.Background(), SettingLanguage, "") != "es-ES" || a.Setting(context.Background(), SettingForceLanguage, "") != "new" {
		t.Fatal("language settings not stored (the setup only forces new items)")
	}
	// Step 2 until finished: the rest of the app waits.
	if resp, _ := b.get("/"); resp.Header.Get("Location") != "/setup/library" {
		t.Fatalf("home during setup → %q", resp.Header.Get("Location"))
	}
	if resp, body := b.get("/setup/library"); resp.StatusCode != http.StatusOK || !strings.Contains(body, "Your current library") {
		t.Fatalf("library step: %d", resp.StatusCode)
	}
	if resp, body := b.post("/setup/library", url.Values{"_csrf": {tok}, "path_movie": {"/nonexistent/movies"}}); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Fix the folders") {
		t.Fatalf("missing folder accepted: %d", resp.StatusCode)
	}
	dir := t.TempDir()
	// The folder browser lists the subfolders of the typed path; picking one fills the input.
	if err := os.MkdirAll(filepath.Join(dir, "Arrival (2016)"), 0o755); err != nil {
		t.Fatal(err)
	}
	if resp, body := b.get("/setup/browse?kind=movie&path_movie=" + url.QueryEscape(dir)); resp.StatusCode != http.StatusOK ||
		!strings.Contains(body, "Arrival (2016)") || strings.Contains(body, "hx-swap-oob") {
		t.Fatalf("browse: %d %s", resp.StatusCode, body)
	}
	if resp, body := b.get("/setup/browse?kind=movie&pick=1&path=" + url.QueryEscape(filepath.Join(dir, "Arrival (2016)"))); resp.StatusCode != http.StatusOK ||
		!strings.Contains(body, `hx-swap-oob="true"`) || !strings.Contains(body, `id="path-movie"`) {
		t.Fatalf("pick: %d %s", resp.StatusCode, body)
	}
	if resp, _ := b.get("/setup/browse?kind=nope"); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown kind: %d", resp.StatusCode)
	}
	if resp, _ := b.post("/setup/library", url.Values{"_csrf": {tok}, "path_movie": {dir}, "monitor": {"on"}}); resp.Header.Get("Location") != "/" {
		t.Fatalf("finish: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if roots, _ := a.RootFolders(context.Background(), "movie"); len(roots) != 1 || roots[0].Path != dir {
		t.Fatalf("root folders %+v", roots)
	}
	if resp, body := b.get("/"); resp.StatusCode != http.StatusOK || !strings.Contains(body, "User menu: admin, Admin") {
		t.Fatalf("home after setup: %d", resp.StatusCode)
	}
	// The setup is closed once done.
	if resp, _ := b.get("/setup"); resp.Header.Get("Location") != "/" {
		t.Fatal("setup should be closed")
	}
	if resp, _ := b.post("/setup", url.Values{"_csrf": {tok}}); resp.StatusCode != http.StatusForbidden {
		t.Fatal("setup POST after setup")
	}
	if resp, _ := b.get("/setup/browse?kind=movie"); resp.StatusCode != http.StatusSeeOther {
		t.Fatal("folder browser open after setup")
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

// Without "require a login" nobody logs in: every visitor is the administrator.
func TestSetupOpenAccess(t *testing.T) {
	ts, a := testServer(t)
	b := newBrowser(t, ts.URL)
	tok := b.csrf("/setup")
	if resp, _ := b.post("/setup", url.Values{"_csrf": {tok}, "username": {"ignored"}}); resp.Header.Get("Location") != "/setup/language" {
		t.Fatalf("open setup → %q", resp.Header.Get("Location"))
	}
	b.post("/setup/language", url.Values{"_csrf": {tok}, "language": {""}, "force_language": {"new"}})
	b.post("/setup/catalogs", url.Values{"_csrf": {tok}, "skip": {"1"}})
	if n, _ := a.CountUsers(context.Background()); n != 0 {
		t.Fatal("no user is created in open mode")
	}
	b.post("/setup/library", url.Values{"_csrf": {tok}, "skip": {"1"}})
	other := newBrowser(t, ts.URL) // another visitor, no session at all
	for _, path := range []string{"/", "/settings", "/settings/users"} {
		if resp, _ := other.get(path); resp.StatusCode != http.StatusOK {
			t.Fatalf("%s in open mode: %d", path, resp.StatusCode)
		}
	}
	if resp, _ := other.get("/login"); resp.Header.Get("Location") != "/" {
		t.Fatal("no login page in open mode")
	}
	if resp, _ := other.get("/account"); resp.Header.Get("Location") != "/settings/users" {
		t.Fatal("no account in open mode")
	}
	if code := apiGet(t, ts.URL+"/api/v1/profiles", ""); code != http.StatusOK {
		t.Fatalf("open API: %d", code)
	}
	_, body := other.get("/")
	if !strings.Contains(body, "Login is off") || strings.Contains(body, "Log out") {
		t.Fatal("the user menu says login is off")
	}

	// Turning the login on creates the single administrator and logs it in.
	tok = other.csrf("/settings/users")
	resp, _ := other.post("/settings/access/login", url.Values{"_csrf": {tok}, "username": {"boss"}, "password": {"boss password!"}, "confirm": {"boss password!"}})
	if resp.Header.Get("Location") != "/settings/users" {
		t.Fatalf("turn on login → %q", resp.Header.Get("Location"))
	}
	if a.Setting(context.Background(), SettingAuthMode, "") != AuthUsers {
		t.Fatal("mode not switched")
	}
	if resp, _ := newBrowser(t, ts.URL).get("/"); resp.Header.Get("Location") != "/login" {
		t.Fatal("a new visitor must log in now")
	}
	if code := apiGet(t, ts.URL+"/api/v1/profiles", ""); code != http.StatusUnauthorized {
		t.Fatalf("API without token: %d", code)
	}
	// And off again.
	other.post("/settings/access/open", url.Values{"_csrf": {tok}})
	if resp, _ := newBrowser(t, ts.URL).get("/"); resp.StatusCode != http.StatusOK {
		t.Fatal("login off again")
	}
}

// There is one administrator: other users cannot be made admins.
func TestSingleAdministrator(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	bob := createUser(t, a, "bob", "bob password!", "user")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	tok := b.csrf("/settings/users")
	b.post("/settings/users", url.Values{"_csrf": {tok}, "username": {"eve"}, "password": {"eve password!"}, "role": {"admin"}})
	if _, err := a.UserByName(context.Background(), "eve"); err == nil {
		t.Fatal("a second admin was created")
	}
	b.post("/settings/users/"+itoa(bob), url.Values{"_csrf": {tok}, "role": {"admin"}})
	if u, _ := a.UserByID(context.Background(), bob); u.Role != "user" {
		t.Fatal("bob was promoted to admin")
	}
	_, body := b.get("/settings/users")
	if strings.Contains(body, `<option value="admin"`) {
		t.Fatal("the role list offers admin")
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

// The stylesheet and scripts are served from the binary.
func TestStaticAssets(t *testing.T) {
	ts, _ := testServer(t)
	for path, ctype := range map[string]string{"/static/arrgo.css": "text/css", "/static/app.css": "text/css", "/static/arrgo.js": "javascript"} {
		resp, err := http.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), ctype) {
			t.Errorf("%s: %d %s", path, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
}

// In the dev container ARRGO_DEV_STATIC_DIR serves the static files from disk, so CSS/JS edits
// need no rebuild.
func TestStaticAssetsFromDevDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.css"), []byte("/* edited */"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "arrgo.css"), []byte("/* design */"), 0o644)
	t.Setenv("ARRGO_DEV_STATIC_DIR", dir)
	ts, _ := testServer(t)
	resp, err := http.Get(ts.URL + "/static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "/* edited */" {
		t.Fatalf("dev static: %d %q", resp.StatusCode, body)
	}
}

// A dev static folder that is not there (the arrgo image run with the development compose
// file) falls back to the built-in files.
func TestStaticAssetsDevDirMissing(t *testing.T) {
	t.Setenv("ARRGO_DEV_STATIC_DIR", filepath.Join(t.TempDir(), "missing"))
	ts, _ := testServer(t)
	resp, err := http.Get(ts.URL + "/static/arrgo.css")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("built-in static: %d", resp.StatusCode)
	}
}
