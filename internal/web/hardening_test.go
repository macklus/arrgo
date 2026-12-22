package web

import (
	"context"
	"net/http"
	"net/url"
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
