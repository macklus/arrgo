package prebuilt

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/store"
)

func newDB(t *testing.T, path string, rows int) *store.DB {
	t.Helper()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.W.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS t (id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	for i := range rows {
		if _, err := db.W.ExecContext(ctx, `INSERT INTO t(v) VALUES (?)`, strings.Repeat("x", 100+i%50)); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func count(t *testing.T, db *store.DB) int {
	t.Helper()
	var n int
	if err := db.R.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Pack splits the compressed database into parts; Download puts it back together, checking
// every hash; Restore replaces an open database with it.
func TestPackDownloadRestore(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	src := newDB(t, filepath.Join(dir, "meta-x.db"), 2000)
	if _, err := src.W.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	src.Close()

	pub := filepath.Join(dir, "pub")
	m, err := Pack(filepath.Join(dir, "meta-x.db"), pub, "meta-x.db.zst.", Manifest{Provider: "x", Schema: "0001"}, 4096)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Parts) < 2 || m.Parts[0].Name != "meta-x.db.zst.000" {
		t.Fatalf("parts %+v", m.Parts)
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(pub)))
	defer srv.Close()

	got, err := FetchManifest(ctx, nil, srv.URL)
	if err != nil || got.SHA256 != m.SHA256 || got.Provider != "x" {
		t.Fatalf("manifest %+v %v", got, err)
	}
	var last int64
	dst := filepath.Join(dir, "download.db")
	if err := Download(ctx, nil, srv.URL, got, dst, func(done, total int64) { last = done }); err != nil {
		t.Fatal(err)
	}
	if last == 0 {
		t.Fatal("no progress reported")
	}

	// The live database (with other content) takes the downloaded one while open.
	live := newDB(t, filepath.Join(dir, "live.db"), 3)
	defer live.Close()
	if err := Restore(ctx, live.W, dst); err != nil {
		t.Fatal(err)
	}
	if n := count(t, live); n != 2000 {
		t.Fatalf("restored rows %d", n)
	}

	// A damaged part is refused and leaves no file behind.
	part := filepath.Join(pub, m.Parts[1].Name)
	b, _ := os.ReadFile(part)
	b[10] ^= 0xff
	os.WriteFile(part, b, 0o644)
	bad := filepath.Join(dir, "bad.db")
	if err := Download(ctx, nil, srv.URL, got, bad, nil); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("damaged part: %v", err)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("a failed download left its file")
	}
	// Nothing published yet.
	if _, err := FetchManifest(ctx, nil, srv.URL+"/missing"); err == nil || !strings.Contains(err.Error(), "not published yet") {
		t.Fatalf("missing manifest: %v", err)
	}
}
