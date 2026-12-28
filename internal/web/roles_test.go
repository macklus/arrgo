package web

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
)

// Done-when of iteration 1: two users with different roles only see what they are allowed to.
func TestRolesSeeOnlyWhatTheyMay(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	uid := createUser(t, a, "alice", "alice password", "user")

	admin := newBrowser(t, ts.URL)
	admin.login("admin", "admin password")
	alice := newBrowser(t, ts.URL)
	alice.login("alice", "alice password")

	_, body := admin.get("/")
	if !strings.Contains(body, `href="/settings"`) {
		t.Fatal("admin should see the settings link")
	}
	_, body = alice.get("/")
	if strings.Contains(body, `href="/settings"`) {
		t.Fatal("a user must not see the settings link")
	}
	for _, p := range []string{"/settings", "/settings/users", "/settings/profiles", "/settings/roots"} {
		if resp, _ := admin.get(p); resp.StatusCode != http.StatusOK {
			t.Errorf("admin %s: %d", p, resp.StatusCode)
		}
		if resp, _ := alice.get(p); resp.StatusCode != http.StatusForbidden {
			t.Errorf("user %s: %d", p, resp.StatusCode)
		}
	}
	// A user cannot create users through a forged POST either.
	tok := alice.csrf("/account")
	if resp, _ := alice.post("/settings/users", url.Values{"_csrf": {tok}, "username": {"mallory"}, "password": {"mallory password"}, "role": {"admin"}}); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("user creating users: %d", resp.StatusCode)
	}
	if _, err := a.UserByName(context.Background(), "mallory"); err == nil {
		t.Fatal("mallory must not exist")
	}

	// API: the token carries the role of its user.
	aliceTok, h, _ := auth.NewAPIToken()
	a.CreateToken(context.Background(), uid, "t", h)
	if code := apiGet(t, ts.URL+"/api/v1/profiles", aliceTok); code != http.StatusOK {
		t.Fatalf("user GET profiles: %d", code)
	}
	if code := apiGet(t, ts.URL+"/api/v1/users", aliceTok); code != http.StatusForbidden {
		t.Fatalf("user GET users: %d", code)
	}

	// Demoting takes effect on the next request without logging out.
	alice2, _ := a.UserByName(context.Background(), "alice")
	a.UpdateUser(context.Background(), alice2.ID, "viewer", false)
	_, body = alice.get("/account")
	if !strings.Contains(body, "User menu: alice, Viewer") {
		t.Fatal("role change should apply at once")
	}
	a.UpdateUser(context.Background(), alice2.ID, "viewer", true)
	if resp, _ := alice.get("/"); resp.Header.Get("Location") != "/login" {
		t.Fatal("a disabled user is logged out")
	}
}

func apiGet(t *testing.T, u, tok string) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Header.Set("X-Api-Key", tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func TestUserManagementKeepsAnAdmin(t *testing.T) {
	ts, a := testServer(t)
	id := createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	tok := b.csrf("/settings/users")
	b.post("/settings/users/"+itoa(id), url.Values{"_csrf": {tok}, "role": {"user"}})
	u, _ := a.UserByID(context.Background(), id)
	if u.Role != "admin" {
		t.Fatal("the last admin cannot be demoted")
	}
	b.post("/settings/users", url.Values{"_csrf": {tok}, "username": {"bob"}, "password": {"bob password!"}, "role": {"viewer"}})
	bob, err := a.UserByName(context.Background(), "bob")
	if err != nil || bob.Role != "viewer" {
		t.Fatalf("bob not created: %v", err)
	}
	b.post("/settings/users/"+itoa(bob.ID)+"/delete", url.Values{"_csrf": {tok}})
	if _, err := a.UserByName(context.Background(), "bob"); err == nil {
		t.Fatal("bob should be deleted")
	}
}

func itoa(n int64) string { return strconvI(n) }

func TestProfilesAndRootsFromTheWeb(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	tok := b.csrf("/settings/profiles/new?kind=movie")
	form := url.Values{"_csrf": {tok}, "name": {"Test"}, "kind": {"movie"}, "qualities": {"WEBDL-720p", "WEBDL-1080p"},
		"min": {"WEBDL-720p"}, "max": {"WEBDL-1080p"}, "upgrades": {"on"}, "size_max_WEBDL-1080p": {"100"}}
	if resp, _ := b.post("/settings/profiles", form); resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("save profile: %d", resp.StatusCode)
	}
	ps, _ := a.Profiles(context.Background())
	if len(ps) != 1 || ps[0].Name != "Test" || len(ps[0].Sizes) != 1 || !ps[0].Upgrades {
		t.Fatalf("profile not saved: %+v", ps)
	}
	form.Set("min", "Bluray-2160p")
	if resp, _ := b.post("/settings/profiles", form); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invalid profile accepted: %d", resp.StatusCode)
	}
	dir := t.TempDir()
	b.post("/settings/roots", url.Values{"_csrf": {tok}, "kind": {"movie"}, "path": {dir}, "profile_id": {itoa(ps[0].ID)}})
	rs, _ := a.RootFolders(context.Background(), "movie")
	if len(rs) != 1 || rs[0].Path != dir {
		t.Fatalf("root folder not saved: %+v", rs)
	}
	b.post("/settings/roots", url.Values{"_csrf": {tok}, "kind": {"movie"}, "path": {"/does/not/exist"}})
	if rs, _ := a.RootFolders(context.Background(), ""); len(rs) != 1 {
		t.Fatal("a missing folder must be rejected")
	}
	// In use: cannot delete the profile.
	b.post("/settings/profiles/"+itoa(ps[0].ID)+"/delete", url.Values{"_csrf": {tok}})
	if ps, _ := a.Profiles(context.Background()); len(ps) != 1 {
		t.Fatal("a profile in use must not be deleted")
	}
}

func TestAccountTokensAndPassword(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "viewer", "viewer password", "viewer")
	b := newBrowser(t, ts.URL)
	b.login("viewer", "viewer password")
	tok := b.csrf("/account")
	_, body := b.post("/account/tokens", url.Values{"_csrf": {tok}, "name": {"phone"}})
	i := strings.Index(body, "arrgo_")
	if i < 0 {
		t.Fatal("the new token is shown once")
	}
	token := body[i : i+len("arrgo_")+43]
	if code := apiGet(t, ts.URL+"/api/v1/me", token); code != http.StatusOK {
		t.Fatalf("new token: %d", code)
	}
	b.post("/account/password", url.Values{"_csrf": {tok}, "current": {"viewer password"}, "password": {"another password"}})
	u, _ := a.UserByName(context.Background(), "viewer")
	if ok, _ := auth.CheckPassword("another password", u.PasswordHash()); !ok {
		t.Fatal("password not changed")
	}
}

func TestLoginLimiterBlocks(t *testing.T) {
	db := testDB(t)
	createUser(t, db, "admin", "admin password", "admin")
	s := New(Options{App: db, Limiter: NewLoginLimiter(2, time.Hour), Log: quietLog()})
	ts := newTS(t, s)
	b := newBrowser(t, ts.URL)
	for i := 0; i < 2; i++ {
		tok := b.csrf("/login")
		b.post("/login", url.Values{"_csrf": {tok}, "username": {"admin"}, "password": {"nope"}})
	}
	tok := b.csrf("/login")
	resp, _ := b.post("/login", url.Values{"_csrf": {tok}, "username": {"admin"}, "password": {"admin password"}})
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("third attempt: %d", resp.StatusCode)
	}
}

func TestSSE(t *testing.T) {
	db := testDB(t)
	createUser(t, db, "admin", "admin password", "admin")
	s := New(Options{App: db, Log: quietLog()})
	ts := newTS(t, s)
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	resp, err := b.c.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	r := bufio.NewReader(resp.Body)
	r.ReadString('\n') // retry line
	r.ReadString('\n')
	deadline := time.Now().Add(2 * time.Second)
	for s.Events.Subscribers() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s.Events.Publish("queue", map[string]int{"id": 7})
	line, _ := r.ReadString('\n')
	data, _ := r.ReadString('\n')
	if line != "event: queue\n" || data != "data: {\"id\":7}\n" {
		t.Fatalf("got %q %q", line, data)
	}
	// Without a session the stream is not available.
	resp2, _ := newBrowser(t, ts.URL).c.Get(ts.URL + "/events")
	io.Copy(io.Discard, resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusSeeOther {
		t.Fatalf("anonymous /events: %d", resp2.StatusCode)
	}
}

// Viewers do not receive health events, and a stream ends once its user is disabled.
func TestSSEFollowsTheRole(t *testing.T) {
	old := ssePing
	ssePing = 50 * time.Millisecond
	t.Cleanup(func() { ssePing = old })
	db := testDB(t)
	createUser(t, db, "admin", "admin password", "admin")
	vid := createUser(t, db, "guest", "guest password", "viewer")
	s := New(Options{App: db, Log: quietLog()})
	ts := newTS(t, s)
	b := newBrowser(t, ts.URL)
	b.login("guest", "guest password")
	resp, err := b.c.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	r.ReadString('\n')
	r.ReadString('\n')
	deadline := time.Now().Add(2 * time.Second)
	for s.Events.Subscribers() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	s.Events.Publish("health", map[string]string{"message": "secret error"})
	s.Events.Publish("queue", map[string]int{"id": 7})
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, "health") {
			t.Fatal("a viewer received a health event")
		}
		if line == "event: queue\n" {
			break
		}
	}
	db.UpdateUser(context.Background(), vid, "viewer", true)
	done := make(chan struct{})
	go func() { io.Copy(io.Discard, r); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the stream of a disabled user goes on")
	}
}

// Quality profiles, Import lists, Exclusions, Parsing and Users are subsections of General:
// one pill for them all, and a tab bar under it with the page open marked.
func TestSettingsGeneralGroup(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	_, body := b.get("/settings/profiles")
	pills := body[strings.Index(body, `class="pills"`):]
	pills = pills[:strings.Index(pills, "</nav>")]
	if !strings.Contains(pills, `href="/settings/general" aria-current="page"`) || strings.Contains(pills, `href="/settings/profiles"`) ||
		strings.Contains(pills, `href="/settings/users"`) {
		t.Fatalf("pills: %s", pills)
	}
	for _, want := range []string{`aria-label="General settings"`, `href="/settings/profiles" aria-current="page">Quality profiles`,
		`href="/settings/lists">Import lists`, `href="/settings/exclusions">Exclusions`, `href="/settings/parsing">Parsing`, `href="/settings/users">Users`} {
		if !strings.Contains(body, want) {
			t.Fatalf("General tab bar lacks %q", want)
		}
	}
	if _, body := b.get("/settings/sources"); strings.Contains(body, `aria-label="General settings"`) {
		t.Fatal("the General tab bar on another section")
	}
}

// The Media servers page has a tile with the logo of each server, green when one is
// connected, and the logo next to each server of the list.
func TestMediaServerTiles(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "admin", "admin password", "admin")
	a.SaveComponent(context.Background(), store.TableMediaServers, store.Component{Name: "Living room", Type: "jellyfin", Enabled: true, Config: map[string]string{}})
	b := newBrowser(t, ts.URL)
	b.login("admin", "admin password")
	_, body := b.get("/settings/mediaservers")
	for _, want := range []string{`class="ptile on" href="/settings/mediaservers/new?type=jellyfin"`, `class="ptile off" href="/settings/mediaservers/new?type=plex"`,
		`src="/static/mediaservers/kodi.svg"`, "1 connected · add", "Living room"} {
		if !strings.Contains(body, want) {
			t.Fatalf("media servers page lacks %q: %s", want, body)
		}
	}
	for _, typ := range []string{"jellyfin", "emby", "plex", "kodi"} {
		if resp, _ := b.get("/static/mediaservers/" + typ + ".svg"); resp.StatusCode != 200 {
			t.Fatalf("logo of %s: %d", typ, resp.StatusCode)
		}
	}
}
