package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
	"github.com/macklus/arrgo/internal/metadata/discogs"
)

// Live providers are connected from Settings → Providers: the key is kept when the field is
// left empty, a provider without its required key stays unusable, and disconnecting keeps
// the key. While off, the chain does not ask it.
func TestLiveProviders(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: srv.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()

	p := w.page("/settings/providers")
	if !strings.Contains(p, "Live providers") || !strings.Contains(p, "/static/providers/discogs.svg") || !strings.Contains(p, "Books") {
		t.Fatalf("live tiles missing: %s", p)
	}
	for _, d := range liveDefs {
		if resp, err := http.Get(srv.URL + "/static/providers/" + d.Info.Name + ".svg"); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("logo of %s: %v", d.Info.Name, resp)
		}
	}
	if p := w.page("/settings/providers?p=discogs"); !strings.Contains(p, `name="f_token"`) || !strings.Contains(p, "Connect") {
		t.Fatalf("discogs panel: %s", p)
	}
	d, _ := liveDefOf("discogs")
	on := a.liveOn(d)

	w.post("/settings/providers/discogs/connect", url.Values{})
	if on() {
		t.Fatal("connected without its token")
	}
	if p := w.page("/settings/providers?p=discogs"); !strings.Contains(p, "needs") {
		t.Fatalf("missing token not shown: %s", p)
	}
	w.post("/settings/providers/discogs/connect", url.Values{"f_token": {"secret"}})
	if !on() || a.Repo.Setting(ctx, liveKey("discogs", "token"), "") != "secret" {
		t.Fatal("not connected with its token")
	}
	if p := w.page("/settings/providers?p=discogs"); strings.Contains(p, "secret") || !strings.Contains(p, "Disconnect") {
		t.Fatalf("panel shows the secret or no Disconnect: %s", p)
	}
	w.post("/settings/providers/discogs", url.Values{"f_token": {""}})
	if a.Repo.Setting(ctx, liveKey("discogs", "token"), "") != "secret" {
		t.Fatal("an empty field removed the saved token")
	}
	w.post("/settings/providers/discogs/disconnect", url.Values{})
	if on() || a.Repo.Setting(ctx, liveKey("discogs", "token"), "") != "secret" {
		t.Fatal("disconnect: still on, or the token was removed")
	}
	if _, err := a.Meta.Lookup(ctx, core.Query{Kind: core.KindMusic, Text: "discogs: Nirvana - Nevermind"}); err != metadata.ErrNotConfigured {
		t.Fatalf("a disconnected provider was asked: %v", err)
	}
	if !a.Meta.Keyed(core.KindMusic, discogs.Info.Name) {
		t.Fatal("discogs ids are not routed to it")
	}
}
