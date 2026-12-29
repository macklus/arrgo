// Package prebuilt publishes and installs prebuilt local catalogs: a provider's meta
// database built once (by a scheduled workflow) and downloaded by every instance instead of
// indexing the provider's dumps for hours.
//
// A prebuilt catalog is a manifest.json next to the database compressed with zstd and split
// into parts below GitHub's 2 GB asset limit. The manifest carries the SHA-256 of every part
// and of the database, and the last meta migration the database has.
package prebuilt

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/klauspost/compress/zstd"
	"modernc.org/sqlite"
)

// Format is the manifest format this build reads and writes.
const Format = 1

// PartSize is the size of each published part (GitHub release assets are limited to 2 GiB).
const PartSize int64 = 1900 << 20

// Manifest describes a published prebuilt catalog.
type Manifest struct {
	Format   int               `json:"format"`
	Provider string            `json:"provider"`
	Schema   string            `json:"schema"` // last meta migration applied to the database
	BuiltAt  time.Time         `json:"built_at"`
	Items    map[string]int    `json:"items"`   // kind → records
	Filters  map[string]string `json:"filters"` // catalog options the database was built with
	// LastSync is the catalog's last_sync (unix seconds) when it is a local backup: the
	// catalog updates itself from there once restored.
	LastSync int64  `json:"last_sync,omitempty"`
	Size     int64  `json:"size"`   // database bytes
	SHA256   string `json:"sha256"` // of the database
	Parts    []Part `json:"parts"`  // the zstd stream of the database, in order
}

// Part is one file of the compressed database.
type Part struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Pack compresses the database at dbPath into dir as <prefix>000, <prefix>001… of at most
// partSize bytes, and writes dir/manifest.json. m's Size, SHA256 and Parts are filled. Use a
// prefix unique to the build, so publishing a new build never changes the parts an older
// manifest lists while someone downloads them.
func Pack(dbPath, dir, prefix string, m Manifest, partSize int64) (Manifest, error) {
	return PackWith(dbPath, dir, prefix, m, PackOptions{PartSize: partSize, Level: zstd.SpeedBetterCompression})
}

// PackOptions tune PackWith.
type PackOptions struct {
	PartSize int64             // 0 = PartSize
	Level    zstd.EncoderLevel // 0 = zstd.SpeedDefault (fast, for local backups)
	Progress Progress          // database bytes read of its size
}

// PackWith is Pack with a compression level and progress.
func PackWith(dbPath, dir, prefix string, m Manifest, o PackOptions) (Manifest, error) {
	partSize := o.PartSize
	if partSize <= 0 {
		partSize = PartSize
	}
	if o.Level == 0 {
		o.Level = zstd.SpeedDefault
	}
	in, err := os.Open(dbPath)
	if err != nil {
		return m, err
	}
	defer in.Close()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return m, err
	}
	pw := &partWriter{dir: dir, prefix: prefix, max: partSize}
	enc, err := zstd.NewWriter(pw, zstd.WithEncoderLevel(o.Level))
	if err != nil {
		return m, err
	}
	sum := sha256.New()
	var src io.Reader = io.TeeReader(in, sum)
	if o.Progress != nil {
		total := int64(0)
		if st, err := in.Stat(); err == nil {
			total = st.Size()
		}
		var done int64
		src = io.TeeReader(src, countWriter(func(n int64) { done += n; o.Progress(done, total) }))
	}
	n, err := io.Copy(enc, src)
	if err != nil {
		enc.Close()
		pw.close()
		return m, err
	}
	if err := enc.Close(); err != nil {
		return m, err
	}
	if err := pw.close(); err != nil {
		return m, err
	}
	m.Format, m.Size, m.SHA256, m.Parts = Format, n, hex.EncodeToString(sum.Sum(nil)), pw.parts
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return m, err
	}
	return m, os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644)
}

// partWriter splits a stream into files of at most max bytes.
type partWriter struct {
	dir, prefix string
	max         int64
	parts       []Part
	f           *os.File
	h           hash.Hash
	n           int64
}

func (w *partWriter) Write(p []byte) (int, error) {
	written := 0
	for len(p) > 0 {
		if w.f == nil || w.n == w.max {
			if err := w.next(); err != nil {
				return written, err
			}
		}
		chunk := p
		if room := w.max - w.n; int64(len(chunk)) > room {
			chunk = chunk[:room]
		}
		k, err := w.f.Write(chunk)
		w.h.Write(chunk[:k])
		w.n += int64(k)
		written += k
		if err != nil {
			return written, err
		}
		p = p[k:]
	}
	return written, nil
}

func (w *partWriter) next() error {
	if err := w.close(); err != nil {
		return err
	}
	name := fmt.Sprintf("%s%03d", w.prefix, len(w.parts))
	f, err := os.Create(filepath.Join(w.dir, name))
	if err != nil {
		return err
	}
	w.f, w.h, w.n = f, sha256.New(), 0
	w.parts = append(w.parts, Part{Name: name})
	return nil
}

func (w *partWriter) close() error {
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	last := &w.parts[len(w.parts)-1]
	last.Size, last.SHA256 = w.n, hex.EncodeToString(w.h.Sum(nil))
	w.f = nil
	return err
}

var errStopped = errors.New("download stopped")

// Progress reports bytes downloaded of the total compressed size.
type Progress func(done, total int64)

// FetchManifest reads base/manifest.json.
func FetchManifest(ctx context.Context, client *http.Client, base string) (Manifest, error) {
	var m Manifest
	body, err := get(ctx, client, base+"/manifest.json")
	if err != nil {
		return m, err
	}
	defer body.Close()
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(&m); err != nil {
		return m, fmt.Errorf("prebuilt manifest: %w", err)
	}
	if m.Format != Format {
		return m, fmt.Errorf("prebuilt catalog format %d is not supported by this version (%d)", m.Format, Format)
	}
	if len(m.Parts) == 0 || m.SHA256 == "" {
		return m, errors.New("prebuilt manifest without parts")
	}
	return m, nil
}

// Download fetches the parts of m from base, checks every hash and writes the database to
// dst (created; removed on failure).
func Download(ctx context.Context, client *http.Client, base string, m Manifest, dst string, progress Progress) (err error) {
	var total int64
	for _, p := range m.Parts {
		total += p.Size
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(dst)
		}
	}()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() { // the parts, checked one by one, make one zstd stream
		var got int64
		for _, p := range m.Parts {
			if err := copyPart(ctx, client, base, p, pw, func(n int64) {
				got += n
				if progress != nil {
					progress(got, total)
				}
			}); err != nil {
				pw.CloseWithError(err)
				done <- err
				return
			}
		}
		done <- pw.Close()
	}()
	dec, err := zstd.NewReader(pr, zstd.WithDecoderConcurrency(1))
	if err != nil {
		pr.CloseWithError(err)
		<-done
		return err
	}
	defer dec.Close()
	sum := sha256.New()
	// Never more than the manifest announces: a tampered part must not fill the disk before
	// the checks at the end catch it.
	n, err := io.Copy(io.MultiWriter(out, sum), io.LimitReader(dec, m.Size+1))
	pr.CloseWithError(errStopped)
	perr := <-done
	switch {
	case perr != nil && !errors.Is(perr, errStopped):
		return perr // a part failed: its error says which
	case err != nil && ctx.Err() == nil:
		return fmt.Errorf("the prebuilt database does not match its manifest: %w", err)
	case err != nil:
		return err
	}
	if n != m.Size || hex.EncodeToString(sum.Sum(nil)) != m.SHA256 {
		return errors.New("the prebuilt database does not match its manifest")
	}
	return out.Sync()
}

func copyPart(ctx context.Context, client *http.Client, base string, p Part, w io.Writer, counted func(int64)) error {
	body, err := get(ctx, client, base+"/"+p.Name)
	if err != nil {
		return err
	}
	defer body.Close()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h, countWriter(counted)), io.LimitReader(body, p.Size+1))
	if err != nil {
		return fmt.Errorf("prebuilt %s: %w", p.Name, err)
	}
	if n != p.Size || hex.EncodeToString(h.Sum(nil)) != p.SHA256 {
		return fmt.Errorf("prebuilt %s does not match its manifest", p.Name)
	}
	return nil
}

type countWriter func(int64)

func (c countWriter) Write(p []byte) (int, error) { c(int64(len(p))); return len(p), nil }

// Fetch opens url with client (a release's FileClient), failing on any status but 200.
func Fetch(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	return get(ctx, client, url)
}

func get(ctx context.Context, client *http.Client, url string) (io.ReadCloser, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%s: not published yet", url)
		}
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// Restore replaces the content of the open database w (its write connection pool) with the
// database file src, page by page through SQLite's backup API. Readers keep working: they see
// the old content until the restore commits.
func Restore(ctx context.Context, w *sql.DB, src string) error {
	conn, err := w.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(dc any) error {
		r, ok := dc.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("the SQLite driver cannot restore")
		}
		b, err := r.NewRestore("file:" + src + "?mode=ro")
		if err != nil {
			return err
		}
		for {
			more, err := b.Step(4096)
			if err != nil {
				b.Finish()
				return err
			}
			if !more {
				break
			}
			if ctx.Err() != nil {
				b.Finish()
				return ctx.Err()
			}
		}
		return b.Finish()
	})
}

// LocalClient reads a manifest and its parts from a folder on disk, so a local backup is
// checked and installed like a published catalog: use it with the base LocalBase.
func LocalClient(dir string) *http.Client {
	t := &http.Transport{}
	t.RegisterProtocol("file", http.NewFileTransport(http.Dir(dir)))
	return &http.Client{Transport: t}
}

// LocalBase is the base address to use with LocalClient.
const LocalBase = "file://local"
