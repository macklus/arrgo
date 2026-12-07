package parse

import (
	"sync"
	"testing"
)

// The indexer parses on one goroutine per CPU: the parsers must be safe for that.
func TestParseConcurrently(t *testing.T) {
	names := []string{
		"Show.Name.S01E02.1080p.WEB-DL.x264-GRP.mkv", "Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.Atmos.H.264-FLUX",
		"[SubsPlease] One Piece - 1093 (1080p) [ABCD1234].mkv", "34x12 Los Simpson @La_Comunidad",
		"Pelicula 2020 [BluRay 1080p][AC3 5.1 Castellano][Sub Esp]", "Some random document about cooking.pdf",
	}
	want := map[string]string{}
	for _, n := range names {
		p, _ := Guess(n, 0)
		want[n] = p.Title + "|" + p.Quality + "|" + p.Group
	}
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				for _, n := range names {
					if p, _ := Guess(n, 0); p.Title+"|"+p.Quality+"|"+p.Group != want[n] {
						t.Errorf("%s: %+v", n, p)
					}
				}
			}
		}()
	}
	wg.Wait()
}
