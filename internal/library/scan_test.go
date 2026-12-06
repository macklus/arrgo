package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestWalkAndCompare(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "Dune (2021) {tmdb-438631}"), 0o755)
	os.MkdirAll(filepath.Join(root, ".recycle"), 0o755)
	os.WriteFile(filepath.Join(root, "Dune (2021) {tmdb-438631}", "Dune.mkv"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, "Dune (2021) {tmdb-438631}", "Dune.nfo"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(root, ".recycle", "old.mkv"), []byte("x"), 0o644)

	disk, err := Walk(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(disk) != 1 {
		t.Fatalf("esperaba 1 fichero de medios, hay %d", len(disk))
	}
	stored := []FileStat{{RelPath: "Gone.mkv", Size: 1}}
	d := Compare(disk, stored)
	if len(d.Added) != 1 || len(d.Removed) != 1 || d.Unchanged != 0 {
		t.Fatalf("diff inesperado: %+v", d)
	}
	d = Compare(disk, disk)
	if d.Unchanged != 1 {
		t.Fatalf("debería estar igual: %+v", d)
	}
}
