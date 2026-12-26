package qbit

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
)

// torrentFile is a minimal single-file torrent.
const torrentFile = "d8:announce3:url4:infod6:lengthi5e4:name5:a.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaaee"

type fakeQbit struct {
	mu       sync.Mutex
	added    map[string]string // field → value of the last add
	state    string
	progress float64
	deleted  string
	seeding  int64 // seeding_time reported, seconds
	v5       bool  // answer the login like qBittorrent 5.x: 204 on success, 401 on failure
}

func (f *fakeQbit) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/api/v2/auth/login" {
			r.ParseForm()
			if r.Form.Get("password") != "secret" {
				if f.v5 {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				io.WriteString(w, "Fails.")
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "s", Path: "/"})
			if f.v5 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			io.WriteString(w, "Ok.")
			return
		}
		if c, err := r.Cookie("SID"); err != nil || c.Value != "s" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/api/v2/app/webapiVersion":
			io.WriteString(w, "2.11.2")
		case "/api/v2/torrents/createCategory":
		case "/api/v2/torrents/add":
			r.ParseMultipartForm(1 << 20)
			f.added = map[string]string{}
			for k, v := range r.MultipartForm.Value {
				f.added[k] = v[0]
			}
			if fh := r.MultipartForm.File["torrents"]; len(fh) > 0 {
				f.added["torrents"] = fh[0].Filename
			}
			io.WriteString(w, "Ok.")
		case "/api/v2/torrents/info":
			io.WriteString(w, `[{"hash":"`+r.URL.Query().Get("hashes")+`","name":"a.mkv","state":"`+f.state+`","progress":`+
				strings.TrimRight(strings.TrimRight(ftoa(f.progress), "0"), ".")+`,"content_path":"/downloads/a.mkv","amount_left":0,"seeding_time":`+strconv.FormatInt(f.seeding, 10)+`}]`)
		case "/api/v2/torrents/delete":
			r.ParseForm()
			f.deleted = r.Form.Get("hashes") + ":" + r.Form.Get("deleteFiles")
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	})
}

func ftoa(f float64) string {
	if f >= 1 {
		return "1"
	}
	return "0.5"
}

func TestAddMagnetStatusRemove(t *testing.T) {
	f := &fakeQbit{state: "downloading", progress: 0.5}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := &Client{URL: srv.URL, Username: "admin", Password: "secret", Category: "arrgo", RatioMax: 2,
		PathMaps: []download.PathMap{{Remote: "/downloads", Local: "/data/downloads/torrent"}}}
	ctx := context.Background()
	if err := c.Test(ctx); err != nil {
		t.Fatal(err)
	}
	hash, err := c.Add(ctx, core.Release{Item: core.Item{Ref: "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=x"}})
	if err != nil || hash != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Fatalf("add: %s %v", hash, err)
	}
	if f.added["urls"] == "" || f.added["category"] != "arrgo" || f.added["ratioLimit"] != "2.00" {
		t.Fatalf("add fields %v", f.added)
	}
	p, err := c.Status(ctx, hash)
	if err != nil || p.Done || p.Percent != 50 {
		t.Fatalf("status %+v %v", p, err)
	}
	f.state, f.progress = "stalledUP", 1
	p, _ = c.Status(ctx, hash)
	if !p.Done || p.Path != "/data/downloads/torrent/a.mkv" || p.SeedDone {
		t.Fatalf("done status %+v", p)
	}
	f.state = "pausedUP"
	if p, _ = c.Status(ctx, hash); !p.SeedDone {
		t.Fatal("pausedUP means seeding goals reached")
	}
	f.state = "error"
	if p, _ = c.Status(ctx, hash); !p.Failed {
		t.Fatal("error state should fail")
	}
	if err := c.Remove(ctx, hash, true); err != nil || f.deleted != hash+":true" {
		t.Fatalf("remove %q %v", f.deleted, err)
	}
}

func TestAddTorrentFileAndRedirect(t *testing.T) {
	f := &fakeQbit{}
	qs := httptest.NewServer(f.handler(t))
	defer qs.Close()
	idx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "magnet:?xt=urn:btih:1111111111111111111111111111111111111111", http.StatusFound)
			return
		}
		io.WriteString(w, torrentFile)
	}))
	defer idx.Close()
	c := &Client{URL: qs.URL, Password: "secret"}
	hash, err := c.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef("torrent+" + idx.URL + "/a.torrent")}})
	want, _ := InfoHash([]byte(torrentFile))
	if err != nil || hash != want || f.added["torrents"] == "" {
		t.Fatalf("torrent add: %s %v %v", hash, err, f.added)
	}
	hash, err = c.Add(context.Background(), core.Release{Item: core.Item{Ref: core.SourceRef("torrent+" + idx.URL + "/redirect")}})
	if err != nil || hash != "1111111111111111111111111111111111111111" {
		t.Fatalf("redirect add: %s %v", hash, err)
	}
}

func TestBadLogin(t *testing.T) {
	f := &fakeQbit{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := &Client{URL: srv.URL, Password: "nope"}
	if err := c.Test(context.Background()); err == nil {
		t.Fatal("wrong password must fail")
	}
}

func TestMagnetBase32(t *testing.T) {
	if h := MagnetHash("magnet:?xt=urn:btih:CIRCGZRTMVSDGNRVMVSDGNRVGM4DIMBX"); len(h) != 40 {
		t.Fatalf("base32 hash %q", h)
	}
	if _, err := InfoHash([]byte("garbage")); err == nil {
		t.Fatal("garbage is not a torrent")
	}
}

// A hash hidden in another parameter, or a reference qBittorrent reads as "every torrent",
// never reaches the client.
func TestMagnetHashOnlyFromXT(t *testing.T) {
	real := strings.Repeat("ab", 20)
	for magnet, want := range map[string]string{
		"magnet:?dn=xxt=urn:btih:all&xt=urn:btih:" + real:          real,
		"magnet:?xt=urn:btih:all":                                  "",
		"magnet:?dn=xt%3Durn%3Abtih%3A" + strings.Repeat("cd", 20): "",
		"magnet:?xt=urn:btih:" + strings.ToUpper(real) + "&tr=x":   real,
	} {
		if got := MagnetHash(magnet); got != want {
			t.Errorf("MagnetHash(%q) = %q, want %q", magnet, got, want)
		}
	}
	c := &Client{URL: "http://127.0.0.1:1"}
	for _, ref := range []string{"all", real + "|" + real, ""} {
		if err := c.Remove(context.Background(), ref, true); err == nil || !strings.Contains(err.Error(), "not an info-hash") {
			t.Errorf("Remove(%q): %v", ref, err)
		}
	}
}

func TestLoginQbittorrent5(t *testing.T) {
	f := &fakeQbit{v5: true}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := &Client{URL: srv.URL, Username: "admin", Password: "secret"}
	if err := c.Test(context.Background()); err != nil {
		t.Fatalf("204 on login must count as success: %v", err)
	}
	bad := &Client{URL: srv.URL, Username: "admin", Password: "wrong"}
	if err := bad.Test(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("want a 401 refusal, got %v", err)
	}
}

// A source's minimum seeding makes qBittorrent seed that long, without a ratio limit that could
// stop it sooner; the seeding time comes back in the status.
func TestMinimumSeeding(t *testing.T) {
	f := &fakeQbit{state: "stalledUP", progress: 1, seeding: 3 * 86400}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := &Client{URL: srv.URL, Username: "admin", Password: "secret", RatioMax: 1, SeedMin: 60}
	ctx := context.Background()
	hash, err := c.Add(ctx, core.Release{Item: core.Item{Ref: "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01"}, MinSeedDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	if f.added["seedingTimeLimit"] != "10080" || f.added["ratioLimit"] != "-1" {
		t.Fatalf("add fields %v", f.added)
	}
	if p, _ := c.Status(ctx, hash); p.Seeding != 72*time.Hour {
		t.Fatalf("seeding %v", p.Seeding)
	}
	// Without a minimum the client's own limits apply.
	c.Add(ctx, core.Release{Item: core.Item{Ref: "magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01"}})
	if f.added["seedingTimeLimit"] != "60" || f.added["ratioLimit"] != "1.00" {
		t.Fatalf("add fields %v", f.added)
	}
}
