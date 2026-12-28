package tv

import "testing"

func TestEpisodeName(t *testing.T) {
	for in, want := range map[string]string{
		"Gran hermano VIP - S05E01 - Gala 1 [720p h264]": "Gala 1",
		"Show.S01E01.720p.HDTV.x264-GRP":                 "",
		"Show.S01E02.The.Second.One.1080p.WEB-DL":        "The Second One",
		"La casa de papel 1x03 - Episodio 3 (HDTV)":      "Episodio 3",
		"Show S02E05E06 Two Parts":                       "Two Parts",
		"No episode here 720p":                           "",
		"Serie - S01E01 [WEB-DL 1080p]":                  "",
	} {
		if got := EpisodeName(in); got != want {
			t.Errorf("EpisodeName(%q) = %q, want %q", in, got, want)
		}
	}
}
