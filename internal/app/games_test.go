package app

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/metadata"
)

// The retro games catalog reads the platforms' DATs (here only the SNES one exists), answers
// game searches narrowed to a platform, and marks a ROM whose hash it lists as verified.
func TestRetroGamesCatalog(t *testing.T) {
	rom := []byte("SUPER MARIO WORLD ROM")
	sum := sha1.Sum(rom)
	dat := fmt.Sprintf(`clrmamepro ( name "Nintendo - Super Nintendo Entertainment System" )
game (
	name "Super Mario World (USA)"
	region "USA"
	rom ( name "Super Mario World (USA).sfc" size %d crc %08x sha1 %s )
)
`, len(rom), crc32.ChecksumIEEE(rom), hex.EncodeToString(sum[:]))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "no-intro/Nintendo - Super Nintendo Entertainment System.dat") ||
			strings.Contains(r.URL.Path, "no-intro/Nintendo%20-%20Super%20Nintendo%20Entertainment%20System.dat") {
			io.WriteString(w, dat)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	liveBaseURL["libretro"] = srv.URL
	defer delete(liveBaseURL, "libretro")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, err := New(ctx, testConfig(t), slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.ctx = ctx
	if a.CatalogEnabled("libretro") {
		t.Fatal("on by default although catalog.live_providers is off")
	}
	if err := a.SaveCatalog(ctx, "libretro", true, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.StartCatalog("libretro"); err != nil {
		t.Fatal(err)
	}
	db := a.MetaDBs["libretro"]
	for i := 0; db.State(ctx, "last_sync") == ""; i++ {
		if i > 200 {
			t.Fatalf("not indexed: %s", a.Repo.Setting(ctx, catalogKey("libretro", "error"), ""))
		}
		time.Sleep(50 * time.Millisecond)
	}
	res, err := a.Meta.Lookup(ctx, core.Query{Kind: core.KindGame, Text: "Super Mario World", Platform: "snes"})
	if err != nil || len(res) != 1 || metadata.Key(res[0]) != "libretro:snes:super-mario-world" || res[0].Extra["platform"] != "snes" {
		t.Fatalf("lookup: %v %+v", err, res)
	}
	if res, _ := a.Meta.Lookup(ctx, core.Query{Kind: core.KindGame, Text: "Super Mario World", Platform: "nes"}); len(res) != 0 {
		t.Fatalf("platform filter: %+v", res)
	}
	e, err := a.Meta.Get(ctx, core.KindGame, metadata.GetID("libretro:snes:super-mario-world"))
	if err != nil || e.Title != "Super Mario World" {
		t.Fatalf("get: %v %+v", err, e)
	}

	// The web: Games section, search narrowed to a platform, add with the platform.
	web := httptest.NewServer(a.Web)
	defer web.Close()
	jar, _ := cookiejar.New(nil)
	w := &webClient{t: t, base: web.URL, c: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	w.setup()
	if p := w.page("/games"); !strings.Contains(p, `href="/games"`) || !strings.Contains(p, "Add game") {
		t.Fatalf("games section: %s", p)
	}
	add := w.page("/games/add?q=Super+Mario+World&platform=snes")
	if !strings.Contains(add, `name="platform"`) || !strings.Contains(add, `value="libretro:snes:super-mario-world"`) {
		t.Fatalf("add page: %s", add)
	}
	roots, _ := a.Repo.RootFolders(ctx, core.KindGame)
	if len(roots) == 0 {
		t.Fatal("no games root folder")
	}
	_, loc, _ := w.post("/games/add", url.Values{"key": {"libretro:snes:super-mario-world"}, "platform": {"snes"},
		"root_id": {fmt.Sprint(roots[0].ID)}, "profile_id": {"0"}})
	if !strings.HasPrefix(loc, "/games/") {
		t.Fatalf("add redirected to %q", loc)
	}
	got, err := a.Repo.EntityByProviderID(ctx, core.KindGame, "libretro", "snes:super-mario-world")
	if err != nil || got.Extra["platform"] != "snes" {
		t.Fatalf("added game: %v %+v", err, got)
	}

	dir := t.TempDir()
	good, bad := filepath.Join(dir, "smw.sfc"), filepath.Join(dir, "hack.sfc")
	os.WriteFile(good, rom, 0o644)
	os.WriteFile(bad, []byte("a hack"), 0o644)
	if !a.verifyGame("snes", []string{good}) || a.verifyGame("snes", []string{bad}) || a.verifyGame("nes", []string{good}) {
		t.Fatal("verification")
	}
	if a.verifyGame("pc", []string{filepath.Join(dir, "setup.exe")}) {
		t.Fatal("an installer is never verified")
	}
}
