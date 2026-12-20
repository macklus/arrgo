package metanode

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/core"
)

// A sync run with WithLimit stops after that many records.
func TestSyncLimit(t *testing.T) {
	ctx := context.Background()
	db, err := metadb.Open(ctx, filepath.Join(t.TempDir(), "meta-tvmaze.db"), "tvmaze", []core.MediaKind{core.KindTV})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	bt := newBatcher(db, time.Now())
	lctx := WithLimit(ctx, 20)
	var stop error
	n := 0
	for i := 0; i < 50 && stop == nil; i++ {
		e := core.Entity{Kind: core.KindTV, Title: fmt.Sprint("Show ", i), IDs: map[string]string{"tvmaze": fmt.Sprint(i)}}
		if stop = bt.add(lctx, metadb.Record{Kind: core.KindTV, ID: fmt.Sprint(i), Entity: &e}); stop == nil {
			n++
		}
	}
	if !errors.Is(stop, ErrLimit) || n != 20 {
		t.Fatalf("added %d, stop %v", n, stop)
	}
	if c := db.Count(ctx)[core.KindTV]; c != 20 {
		t.Fatalf("stored %d", c)
	}
	if WithLimit(ctx, 0) != ctx {
		t.Fatal("no limit: the context is unchanged")
	}
}
