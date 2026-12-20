package unpack

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSafeJoin(t *testing.T) {
	if _, err := SafeJoin("/data/.tmp/x", "movie/file.mkv"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../etc/passwd", "a/../../b", "/etc/passwd"} {
		if _, err := SafeJoin("/data/.tmp/x", bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestVolumes(t *testing.T) {
	cases := map[string]bool{
		"Movie.part1.rar": true, "Movie.part2.rar": false, "Movie.part01.rar": true,
		"Movie.7z.001": true, "Movie.rar": true, "Movie.mkv": false,
	}
	for n, want := range cases {
		if FirstVolume(n) != want {
			t.Errorf("%s: want %v", n, want)
		}
	}
	if !Suspicious("Movie.1080p.exe") || Suspicious("Movie.mkv") {
		t.Fatal("Suspicious is wrong")
	}
}

func TestXtractrRARAndMultiVolume(t *testing.T) {
	dir := t.TempDir()
	rar := filepath.Join(dir, "Movie.2020.1080p.WEB-DL-GRP.rar")
	if err := WriteStoredRAR(rar, map[string][]byte{"Movie.2020.1080p.WEB-DL-GRP.mkv": []byte("matroska bytes")}); err != nil {
		t.Fatal(err)
	}
	x := &Xtractr{TmpDir: filepath.Join(dir, "tmp")}
	files, cleanup, err := x.Unpack(context.Background(), 7, []string{rar})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "Movie.2020.1080p.WEB-DL-GRP.mkv" {
		t.Fatalf("files %v", files)
	}
	if b, _ := os.ReadFile(files[0]); string(b) != "matroska bytes" {
		t.Fatalf("content %q", b)
	}
	cleanup()
	if _, err := os.Stat(filepath.Join(dir, "tmp", "7")); !os.IsNotExist(err) {
		t.Fatal("cleanup should remove the job folder")
	}
	files, cleanup, err = x.Unpack(context.Background(), 8, []string{"testdata/multivol.part1.rar"})
	if err != nil || len(files) != 5 {
		t.Fatalf("multi-volume: %v %v", files, err)
	}
	cleanup()
}

func TestXtractrRefusesExecutables(t *testing.T) {
	dir := t.TempDir()
	rar := filepath.Join(dir, "x.rar")
	WriteStoredRAR(rar, map[string][]byte{"Movie.mkv.exe": []byte("MZ")})
	_, cleanup, err := (&Xtractr{TmpDir: dir}).Unpack(context.Background(), 1, []string{rar})
	if cleanup != nil {
		defer cleanup()
	}
	if !errors.Is(err, ErrSuspicious) {
		t.Fatalf("err = %v", err)
	}
}
