package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A password change ends the user's other sessions; a session never passes to a new user
// that gets the id of a deleted one.
func TestSessionsFollowThePassword(t *testing.T) {
	ts, a := testServer(t)
	ctx := context.Background()
	createUser(t, a, "admin", "admin password", "admin")
	uid := createUser(t, a, "bob", "bob password!", "user")
	laptop, phone := newBrowser(t, ts.URL), newBrowser(t, ts.URL)
	laptop.login("bob", "bob password!")
	phone.login("bob", "bob password!")

	tok := laptop.csrf("/account")
	laptop.post("/account/password", url.Values{"_csrf": {tok}, "current": {"bob password!"}, "password": {"a new long password"}})
	if resp, _ := laptop.get("/account"); resp.StatusCode != http.StatusOK {
		t.Fatalf("the session that changed the password goes on: %d", resp.StatusCode)
	}
	if resp, _ := phone.get("/"); resp.Header.Get("Location") != "/login" {
		t.Fatal("the other session must end")
	}

	// Deleting bob and creating carol with the same id: bob's cookie is not carol's.
	if err := a.DeleteUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if cid := createUser(t, a, "carol", "carol password", "admin"); cid != uid {
		t.Skipf("id not reused (%d, %d)", cid, uid)
	}
	if resp, _ := laptop.get("/"); resp.Header.Get("Location") != "/login" {
		t.Fatal("a deleted user's session must not open the new user's account")
	}
}

// Wrong current passwords are throttled like logins.
func TestAccountPasswordIsThrottled(t *testing.T) {
	ts, a := testServer(t)
	createUser(t, a, "bob", "bob password!", "user")
	b := newBrowser(t, ts.URL)
	b.login("bob", "bob password!")
	tok := b.csrf("/account")
	for i := 0; i < 12; i++ {
		b.post("/account/password", url.Values{"_csrf": {tok}, "current": {"guess"}, "password": {"a new long password"}})
	}
	b.post("/account/password", url.Values{"_csrf": {tok}, "current": {"bob password!"}, "password": {"a new long password"}})
	b2 := newBrowser(t, ts.URL)
	b2.login("bob", "bob password!") // still the old password: the last try was blocked
}

// In open mode the API needs no key, so another web site must not drive it from a browser.
func TestOpenAPIRefusesCrossSiteWrites(t *testing.T) {
	ts, a := testServer(t)
	ctx := context.Background()
	a.SetSetting(ctx, SettingAuthMode, AuthOpen)
	a.SetSetting(ctx, SettingSetupStep, stepDone)
	post := func(hdr map[string]string) int {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/system/backup", strings.NewReader(""))
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}); code != http.StatusForbidden {
		t.Fatalf("cross-site browser POST: %d", code)
	}
	if code := post(map[string]string{"Origin": "http://192.168.1.66:8000"}); code != http.StatusForbidden {
		t.Fatalf("foreign Origin: %d", code)
	}
	if code := post(nil); code == http.StatusForbidden {
		t.Fatalf("a script without browser headers is the owner's: %d", code)
	}
	if code := apiGet(t, ts.URL+"/api/v1/profiles", ""); code != http.StatusOK {
		t.Fatalf("reads stay open: %d", code)
	}
}

// Bodies are limited before anything parses them, also on the login page.
func TestBodyLimit(t *testing.T) {
	ts, _ := testServer(t)
	big := strings.NewReader("username=a&password=" + strings.Repeat("x", 5<<20))
	resp, err := http.Post(ts.URL+"/login", "application/x-www-form-urlencoded", big)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("5 MiB login: %d", resp.StatusCode)
	}
}

// Every page carries a CSP without inline scripts, and no template brings one back: no
// <script> without src, no on…= handlers, no eval-based htmx trigger filters.
func TestContentSecurityPolicy(t *testing.T) {
	ts, _ := testServer(t)
	resp, err := http.Get(ts.URL + "/setup")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self';") || strings.Contains(csp, "unsafe-eval") || !strings.Contains(csp, "frame-ancestors 'self'") {
		t.Fatalf("CSP %q", csp)
	}
	if !strings.Contains(string(body), `"allowEval":false`) {
		t.Fatal("htmx may still eval")
	}
	files, _ := filepath.Glob("views/*.templ")
	inline := regexp.MustCompile(`<script(\s[^>]*)?>|\son[a-z]+="|\[document\.`)
	for _, f := range files {
		b, _ := os.ReadFile(f)
		for _, m := range inline.FindAllString(string(b), -1) {
			if strings.Contains(m, "<script") && strings.Contains(m, "src=") {
				continue
			}
			t.Errorf("%s: %q is blocked by the CSP", f, m)
		}
	}
}

// A password change revokes the user's API tokens when asked, and only then.
func TestPasswordChangeRevokesTokens(t *testing.T) {
	ts, a := testServer(t)
	ctx := context.Background()
	createUser(t, a, "admin", "admin password", "admin")
	uid := createUser(t, a, "bob", "bob password!", "user")
	b := newBrowser(t, ts.URL)
	b.login("bob", "bob password!")
	tok := b.csrf("/account")
	b.post("/account/tokens", url.Values{"_csrf": {tok}, "name": {"script"}})
	b.post("/account/password", url.Values{"_csrf": {tok}, "current": {"bob password!"}, "password": {"a new long password"}})
	if toks, _ := a.Tokens(ctx, uid); len(toks) != 1 {
		t.Fatalf("tokens after a plain change: %d", len(toks))
	}
	tok = b.csrf("/account")
	b.post("/account/password", url.Values{"_csrf": {tok}, "current": {"a new long password"}, "password": {"another long password"}, "revoke_tokens": {"on"}})
	if toks, _ := a.Tokens(ctx, uid); len(toks) != 0 {
		t.Fatalf("tokens after revoking: %d", len(toks))
	}
}

// A title with line breaks cannot start a new iCalendar property.
func TestICSEscape(t *testing.T) {
	if got := icsEscape("Show\r\nX-EVIL:1\rY;Z,W\\"); got != `Show\nX-EVIL:1\nY\;Z\,W\\` {
		t.Fatalf("%q", got)
	}
}
