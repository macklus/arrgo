package download

import (
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

func TestScheme(t *testing.T) {
	for ref, want := range map[core.SourceRef]string{
		"magnet:?xt=1": SchemeMagnet, "torrent+http://x": SchemeTorrent, "nzb+https://x": SchemeNZB,
		"tg://-100/5": SchemeTelegram, "https://x/file.mkv": SchemeHTTP, "ftp://x": "",
	} {
		if Scheme(ref) != want {
			t.Errorf("%s → %s", ref, Scheme(ref))
		}
	}
	if StripPrefix("torrent+http://x/a.torrent") != "http://x/a.torrent" {
		t.Fatal("strip")
	}
}

func TestPathMaps(t *testing.T) {
	maps := ParsePathMaps("/downloads=/data/downloads/torrent, /downloads/tv=/data/tv")
	if ToLocal("/downloads/tv/x.mkv", maps) != "/data/tv/x.mkv" || ToLocal("/downloads/a", maps) != "/data/downloads/torrent/a" || ToLocal("/other", maps) != "/other" {
		t.Fatalf("maps %v", maps)
	}
}
