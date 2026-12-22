package indexpack

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/indexer"
	"github.com/macklus/arrgo/internal/kit/pack"
	"github.com/macklus/arrgo/internal/media/parse"
	tgsource "github.com/macklus/arrgo/internal/source/telegram"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
)

type instance struct {
	app   store.App
	index store.Index
	svc   *Service
	srcID int64
}

func newInstance(t *testing.T, name string, api telegram.API) *instance {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	appDB, _ := store.OpenMigrated(ctx, filepath.Join(dir, "app.db"), "app")
	idxDB, _ := store.OpenMigrated(ctx, filepath.Join(dir, "index.db"), "index")
	t.Cleanup(func() { appDB.Close(); idxDB.Close() })
	app := store.App{DB: appDB}
	key, err := pack.LoadOrCreateKey(filepath.Join(dir, "keys", "ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	src, _ := app.SaveComponent(ctx, store.TableSources, store.Component{Name: "friends", Type: "telegram", Enabled: true,
		Config: map[string]string{"channel": "https://t.me/+Friends1"}})
	peers := &telegram.Peers{API: api, Store: app}
	svc := &Service{App: app, Index: store.Index{DB: idxDB}, Peers: peers, Key: key, Publisher: func() string { return name },
		Dir: filepath.Join(dir, "packs"), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return &instance{app: app, index: store.Index{DB: idxDB}, svc: svc, srcID: src}
}

// poll indexes the channel on this instance like the indexer would.
func (in *instance) poll(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	src := &tgsource.Source{ID: in.srcID, Ref: "https://t.me/+Friends1", Peers: in.svc.Peers.ForAccount(0)}
	cur, _ := in.index.Cursor(ctx, in.srcID)
	items, next, err := src.Poll(ctx, cur)
	if err != nil {
		t.Fatal(err)
	}
	for i := range items {
		items[i].Parsed, _ = indexer.DefaultParse(items[i].Title, 0, "")
	}
	in.index.UpsertParsed(ctx, items, parse.Version)
	in.index.SetCursor(ctx, in.srcID, next)
}

func channel(t *testing.T) (*telegram.Fake, telegram.Channel) {
	f := telegram.NewFake()
	f.Authorize()
	ch := telegram.Channel{ID: 4242, AccessHash: 7, Title: "Friends"}
	f.AddChannel(ch, "Friends1")
	for i := 0; i < 12; i++ {
		f.Post(ch.ID, "", "Movie"+strconv.Itoa(i)+".2020.1080p.WEB-DL-GRP.mkv", bytes.Repeat([]byte{'x'}, i+1))
	}
	return f, ch
}

// Done-when of iteration 8: export on one instance, verified import on another.
func TestExportOnOneImportOnAnother(t *testing.T) {
	ctx := context.Background()
	f, ch := channel(t)
	alice := newInstance(t, "alice", f)
	bob := newInstance(t, "bob", f)
	alice.poll(t)

	row, err := alice.svc.Export(ctx, alice.srcID, true)
	if err != nil {
		t.Fatal(err)
	}
	if row.Count != 12 || row.From != "1" || row.To != "12" {
		t.Fatalf("exported %+v", row)
	}
	b, _ := os.ReadFile(row.File)
	if strings.Contains(string(b), "AccessHash") {
		t.Fatal("access hashes never leave the instance")
	}
	res, err := bob.svc.ImportUpload(ctx, bytes.NewReader(b), filepath.Base(row.File))
	if err != nil || res.Imported != 12 || res.Pack.Status != "imported" {
		t.Fatalf("import: %+v %v", res, err)
	}
	if n := bob.index.CountBySource(ctx)[bob.srcID]; n != 12 {
		t.Fatalf("bob indexed %d items", n)
	}
	if cur, _ := bob.index.Cursor(ctx, bob.srcID); cur != "12" {
		t.Fatalf("cursor should jump to 12, is %q", cur)
	}
	items, _ := bob.index.ByTitles(ctx, core.KindMovie, []string{"movie3"}, 0)
	if len(items) != 1 || items[0].Parsed.Quality != "WEBDL-1080p" {
		t.Fatalf("items are parsed with bob's parser: %+v", items)
	}
	if pub, err := bob.app.Publisher(ctx, pack.PublicKey(alice.svc.Key)); err != nil || pub.Trust != TrustAuto || pub.Name != "alice" {
		t.Fatalf("trust on first use: %+v %v", pub, err)
	}
	// Delta: only what is new since the last export.
	f.Post(ch.ID, "", "Late.Movie.2021.720p.WEB-DL-GRP.mkv", []byte("late"))
	alice.poll(t)
	delta, err := alice.svc.Export(ctx, alice.srcID, false)
	if err != nil || delta.Count != 1 || delta.From != "13" {
		t.Fatalf("delta %+v %v", delta, err)
	}
	if _, err := alice.svc.Export(ctx, alice.srcID, false); err == nil {
		t.Fatal("nothing new: no pack")
	}
}

func writePack(t *testing.T, priv ed25519.PrivateKey, name string, items string, count int) []byte {
	var buf bytes.Buffer
	m := pack.Manifest{Kind: pack.KindIndex, Source: "tg:4242", From: "1", To: "1", Count: count, Publisher: name}
	if err := pack.Write(&buf, &m, []byte(items), priv); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestForgedPacksAreRejected(t *testing.T) {
	ctx := context.Background()
	f, _ := channel(t)
	bob := newInstance(t, "bob", f)
	_, mallory, _ := ed25519.GenerateKey(nil)

	// The item does not match the channel: sampling over MTProto refuses it.
	lie := `{"guid":"4242:1","title":"Totally.Different.2020.1080p","size":1,"ref":"tg://4242/1"}` + "\n"
	res, err := bob.svc.ImportUpload(ctx, bytes.NewReader(writePack(t, mallory, "mallory", lie, 1)), "x.tar.zst")
	if err == nil || res.Pack.Status != "rejected" || !strings.Contains(err.Error(), "differs from the channel") {
		t.Fatalf("lying pack: %+v %v", res.Pack, err)
	}
	// A reference to another channel is refused.
	other := `{"guid":"9:1","title":"X","size":1,"ref":"tg://9/1"}` + "\n"
	if _, err := bob.svc.ImportUpload(ctx, bytes.NewReader(writePack(t, mallory, "mallory", other, 1)), "y.tar.zst"); err == nil {
		t.Fatal("items outside the channel must be refused")
	}
	// Impersonation: a second key claiming the name "mallory".
	_, impostor, _ := ed25519.GenerateKey(nil)
	good := `{"guid":"4242:1","title":"Movie0.2020.1080p.WEB-DL-GRP","size":1,"ref":"tg://4242/1"}` + "\n"
	if _, err := bob.svc.ImportUpload(ctx, bytes.NewReader(writePack(t, impostor, "mallory", good, 1)), "z.tar.zst"); err == nil || !strings.Contains(err.Error(), "another key") {
		t.Fatalf("impersonation: %v", err)
	}
	// Tampered bytes.
	b := writePack(t, mallory, "mallory", good, 1)
	b[len(b)-5] ^= 0xff
	if _, err := bob.svc.ImportUpload(ctx, bytes.NewReader(b), "t.tar.zst"); err == nil {
		t.Fatal("tampered pack")
	}
}

func TestChannelPacksWaitForTrust(t *testing.T) {
	ctx := context.Background()
	f, ch := channel(t)
	alice := newInstance(t, "alice", f)
	bob := newInstance(t, "bob", f)
	alice.poll(t)
	row, err := alice.svc.Export(ctx, alice.srcID, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := alice.svc.Publish(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
	// Bob's poller finds the #arrgo-index message and hands it over.
	src := &tgsource.Source{ID: bob.srcID, Ref: "https://t.me/+Friends1", Peers: bob.svc.Peers.ForAccount(0), OnPack: bob.svc.HandleChannelPack}
	items, _, err := src.Poll(ctx, "12")
	if err != nil || len(items) != 0 {
		t.Fatalf("the pack message is not an item: %v %v", items, err)
	}
	packs, _ := bob.app.Packs(ctx, "incoming", 10)
	if len(packs) != 1 || packs[0].Status != "pending" {
		t.Fatalf("channel pack from an unknown publisher waits: %+v", packs)
	}
	res, err := bob.svc.Approve(ctx, packs[0].ID)
	if err != nil || res.Imported != 12 {
		t.Fatalf("approve: %+v %v", res, err)
	}
	_ = ch
}
