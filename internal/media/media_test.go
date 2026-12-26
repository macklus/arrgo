package media

import "testing"

func TestIsExtra(t *testing.T) {
	for rel, want := range map[string]bool{
		"Heat (1995)/Heat (1995).mkv": false, "Heat (1995)/Trailers/Heat.mkv": true, "Heat (1995)/Heat-trailer.mkv": true,
		"Heat (1995)/Behind The Scenes/x.mkv": true, "Heat (1995)/sample.mkv": true, "Show/Specials/Show - S00E01.mkv": false,
		"The Other Guys (2010)/The Other Guys (2010).mkv": false,
	} {
		if got := IsExtra(rel); got != want {
			t.Errorf("%s: %v", rel, got)
		}
	}
}
