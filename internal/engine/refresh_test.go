package engine

import (
	"testing"

	"github.com/macklus/arrgo/internal/core"
)

// Series refresh by TMDB id, or by the live provider they were added from.
func TestRefreshKey(t *testing.T) {
	for want, ids := range map[string]map[string]string{
		"1399":      {"tmdb": "1399", "tvmaze": "82"},
		"tvmaze:82": {"tvmaze": "82", "imdb": "tt0944947"},
		"anilist:1": {"anilist": "1"},
		"":          {"imdb": "tt1"},
	} {
		if got := refreshKey(core.Entity{IDs: ids}); got != want {
			t.Errorf("%v: %q, want %q", ids, got, want)
		}
	}
}
