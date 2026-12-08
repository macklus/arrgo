package web

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestListFolders(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"movies/Arrival (2016)", "movies/Dune (2021)", "tv", "@eaDir", ".hidden", "Books"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "tv"), filepath.Join(root, "series")); err != nil {
		t.Fatal(err)
	}

	l := listFolders(root)
	var names []string
	for _, d := range l.Dirs {
		names = append(names, d.Name)
	}
	if got, want := names, []string{"Books", "movies", "series", "tv"}; !slices.Equal(got, want) {
		t.Fatalf("dirs %v, want %v (files, hidden and @ folders left out, symlinked folders kept, sorted)", got, want)
	}
	if l.Path != root || l.Parent != filepath.Dir(root) || l.Note != "" {
		t.Fatalf("listing %+v", l)
	}
	if l.Dirs[1].Count != 2 || l.Dirs[0].Count != 0 {
		t.Fatalf("counts %+v", l.Dirs)
	}

	// A folder that does not exist opens its nearest existing parent and says so.
	l = listFolders(filepath.Join(root, "movies", "missing", "deeper"))
	if l.Path != filepath.Join(root, "movies") || l.Note == "" {
		t.Fatalf("missing folder: %+v", l)
	}
	// The top has no parent.
	if l = listFolders("/"); l.Parent != "" || l.Path != "/" {
		t.Fatalf("root: %+v", l)
	}
	// Relative paths are not followed.
	if l = listFolders("relative/path"); !filepath.IsAbs(l.Path) {
		t.Fatalf("relative: %+v", l)
	}
}
