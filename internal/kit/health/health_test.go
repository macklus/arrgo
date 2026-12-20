package health

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

type badClient struct{}

func (badClient) Name() string                                      { return "qbit" }
func (badClient) Handles(core.SourceRef) bool                       { return true }
func (badClient) Add(context.Context, core.Release) (string, error) { return "", nil }
func (badClient) Status(context.Context, string) (core.Progress, error) {
	return core.Progress{}, nil
}
func (badClient) Remove(context.Context, string, bool) error { return nil }
func (badClient) Test(context.Context) error                 { return errors.New("connection refused") }

func TestChecksAndNotifications(t *testing.T) {
	ctx := context.Background()
	db, _ := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	defer db.Close()
	a := store.App{DB: db}
	a.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindMovie, Path: t.TempDir()})
	a.SaveRootFolder(ctx, store.RootFolder{Kind: core.KindTV, Path: "/does/not/exist"})
	var mu sync.Mutex
	var sent []core.Event
	c := &Checker{App: a, ConfigDir: t.TempDir(),
		Clients:    func() []core.Downloader { return []core.Downloader{badClient{}} },
		Sources:    func() []SourceStatus { return []SourceStatus{{Name: "jackett", Failures: 4, LastError: "timeout"}} },
		MetadataOK: func(core.MediaKind) bool { return false },
		Announce: func(_ context.Context, e core.Event) {
			mu.Lock()
			sent = append(sent, e)
			mu.Unlock()
		}}
	res := c.Run(ctx)
	levels := map[string]string{}
	for _, r := range res {
		levels[r.Name] = r.Level
	}
	if levels["Root folder /does/not/exist"] != Error || levels["Download client qbit"] != Error || levels["Source jackett"] != Error ||
		levels["ffprobe"] != Warn || levels["Backups"] != Warn || levels["Metadata for movie"] != Warn {
		t.Fatalf("levels %v", levels)
	}
	n := len(sent)
	if n == 0 {
		t.Fatal("problems are notified")
	}
	c.Run(ctx)
	if len(sent) != n {
		t.Fatal("unchanged problems are not notified again")
	}
	if len(c.Problems()) == 0 {
		t.Fatal("Problems() should list them")
	}
}
