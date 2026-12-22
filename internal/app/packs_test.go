package app

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

func startWithFakeTG(t *testing.T, ctx context.Context, fake *telegram.Fake) (*App, *httptest.Server, *webClient) {
	t.Helper()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	a.Telegram.New = func(telegram.Account) telegram.API { return fake }
	if _, err := a.Repo.SaveTelegramAccount(ctx, store.TelegramAccount{Name: "Telegram"}); err != nil {
		t.Fatal(err)
	}
	a.Repo.SaveComponent(ctx, store.TableSources, store.Component{Name: "friends", Type: "telegram", Enabled: true, Interval: 3600,
		Config: map[string]string{"channel": "https://t.me/+Friends1"}})
	h, _ := auth.HashPassword("admin password")
	a.Repo.CreateUser(ctx, "admin", h, "admin")
	a.Start(ctx)
	srv := httptest.NewServer(a.Web)
	t.Cleanup(srv.Close)
	return a, srv, login(t, srv.URL, "admin", "admin password")
}

// Done-when of iteration 8 through the web: export on one instance, verified import on another.
func TestIndexPackBetweenInstances(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake := telegram.NewFake()
	fake.Authorize()
	fake.AddChannel(telegram.Channel{ID: 5150, AccessHash: 3}, "Friends1")
	for _, n := range []string{"Alien.1979.1080p.BluRay-GRP.mkv", "Heat.1995.1080p.BluRay-GRP.mkv", "Ronin.1998.720p.WEB-DL-GRP.mkv"} {
		fake.Post(5150, "", n, []byte(n))
	}
	a, _, wa := startWithFakeTG(t, ctx, fake)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.Index.CountBySource(ctx)[1] < 3 {
		time.Sleep(20 * time.Millisecond)
	}
	wa.post("/settings/packs/export", url.Values{"source_id": {"1"}, "full": {"on"}})
	out, _ := a.Repo.Packs(ctx, "outgoing", 1)
	if len(out) != 1 || out[0].Count != 3 {
		t.Fatalf("export: %+v", out)
	}
	resp, err := wa.c.Get(wa.base + "/settings/packs/" + itoa(out[0].ID) + "/download")
	if err != nil {
		t.Fatal(err)
	}
	packBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || len(packBytes) < 4 || packBytes[0] != 0x28 {
		t.Fatalf("download: %d %q", resp.StatusCode, packBytes[:min(len(packBytes), 200)])
	}

	// Instance B: its source has not polled (huge interval, cursor set past the end so the
	// pack is the only way in).
	b, srvB, wb := startWithFakeTG(t, ctx, fake)
	_ = srvB
	time.Sleep(100 * time.Millisecond)
	b.Index.DeleteSource(ctx, 1)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("_csrf", wb.csrf("/settings/packs"))
	fw, _ := mw.CreateFormFile("file", "index.tar.zst")
	fw.Write(packBytes)
	mw.Close()
	req, _ := http.NewRequest(http.MethodPost, wb.base+"/settings/packs/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err = wb.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if n := b.Index.CountBySource(ctx)[1]; n != 3 {
		in, _ := b.Repo.Packs(ctx, "", 5)
		t.Fatalf("instance B has %d items after the import (status %d, packs %+v)", n, resp.StatusCode, in)
	}
	if cur, _ := b.Index.Cursor(ctx, 1); cur != "3" {
		t.Fatalf("cursor %q", cur)
	}
	if p := wb.page("/settings/packs"); !strings.Contains(p, "imported") {
		t.Fatalf("packs page: %s", p)
	}
}

func TestBackupDownload(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _, w := startWithFakeTG(t, ctx, telegram.NewFake())
	w.post("/settings/backup", url.Values{})
	entries, _ := a.Repo.Packs(ctx, "", 1)
	_ = entries
	page := w.page("/settings/backups")
	i := strings.Index(page, "/settings/backups/app-")
	if i < 0 {
		t.Fatalf("no backup listed: %s", page)
	}
	link := page[i : i+strings.Index(page[i:], `"`)]
	resp, err := w.c.Get(w.base + link)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(string(b), "SQLite format 3") {
		t.Fatalf("backup download: %d %q", resp.StatusCode, b[:min(len(b), 40)])
	}
}
