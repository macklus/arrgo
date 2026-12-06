package unpack

import "testing"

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
