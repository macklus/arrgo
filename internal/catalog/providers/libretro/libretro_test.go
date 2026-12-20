package libretro

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/platform"
)

const parseFixture = `clrmamepro (
	name "Nintendo - Super Nintendo Entertainment System"
	version "2026.11.14"
)

game (
	name "Chrono \"Trigger\" (USA)"
	description "Chrono \"Trigger\" (USA)"
	region "USA"
	releaseyear 1995
	rom ( name "Chrono Trigger (USA).sfc" size 4194304 crc 2d206bf7 md5 a2bc447961e52fd2227baed164f729dc sha1 de5822f4f2f7a55acb8926d4c0eaa63d5d989312 )
)
game (
	name "Final Fantasy VII (USA) (Disc 1)"
	serial "SCUS-94163"
	rom ( name "Final Fantasy VII (USA) (Disc 1).cue" size 1234 crc 11111111 )
	rom ( name "Final Fantasy VII (USA) (Disc 1).bin" size 747435024 crc 1459CBEF serial "SCUS-94163" )
)
game (
	name flagrall
	manufacturer "Promat"
	year "1996"
	rom ( name flagrall.zip size 1887701 crc 69F5767F )
	sample ( name "x.wav" )
)
resource ( name "ignored" rom ( name "bios.bin" ) )
game (
	comment "Path\\Name"
	genre "Action / Shooter"
	rom ( crc 05FBB855 )
)
`

func TestParseDAT(t *testing.T) {
	games, err := ParseDAT(strings.NewReader(parseFixture))
	if err != nil {
		t.Fatal(err)
	}
	if len(games) != 4 {
		t.Fatalf("got %d games, want 4: %+v", len(games), games)
	}
	g := games[0]
	if g.Name != `Chrono "Trigger" (USA)` || g.Region != "USA" || g.ReleaseYear != "1995" {
		t.Errorf("game 0 = %+v", g)
	}
	r := g.ROMs[0]
	if r.Size != 4194304 || r.CRC != "2D206BF7" || r.MD5 != "A2BC447961E52FD2227BAED164F729DC" || r.SHA1 != "DE5822F4F2F7A55ACB8926D4C0EAA63D5D989312" {
		t.Errorf("rom 0 = %+v", r)
	}
	if g := games[1]; len(g.ROMs) != 2 || g.Serial != "SCUS-94163" || g.ROMs[1].Serial != "SCUS-94163" || g.ROMs[0].Serial != "" || g.ReleaseYear != "" {
		t.Errorf("game 1 = %+v", g)
	}
	if g := games[2]; g.Name != "flagrall" || g.Publisher != "Promat" || g.ReleaseYear != "1996" || len(g.ROMs) != 1 || g.ROMs[0].Name != "flagrall.zip" {
		t.Errorf("game 2 = %+v", g)
	}
	if g := games[3]; g.Comment != `Path\Name` || g.Genre != "Action / Shooter" || g.ROMs[0].CRC != "05FBB855" {
		t.Errorf("game 3 = %+v", g)
	}
}

func TestParseDATErrors(t *testing.T) {
	for _, in := range []string{
		`game ( name "unterminated )`,
		`game ( name "x" rom ( crc 1 )`,
		`game name`,
		`<?xml version="1.0"?><datafile/>`,
	} {
		if _, err := ParseDAT(strings.NewReader(in)); err == nil {
			t.Errorf("ParseDAT(%q): no error", in)
		}
	}
}

func TestBaseTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Super Mario World (USA)":                               "Super Mario World",
		"Super Mario World (Europe) (Rev 1)":                    "Super Mario World",
		"Legend of Zelda, The - A Link to the Past (USA)":       "The Legend of Zelda - A Link to the Past",
		"Legend of Zelda, The: A Link to the Past (Europe)":     "The Legend of Zelda: A Link to the Past",
		"7th Saga, The (USA)":                                   "The 7th Saga",
		"Boy and His Blob, A - Trouble on Blobolonia (USA)":     "A Boy and His Blob - Trouble on Blobolonia",
		"Addams Family, The - Pugsley's Scavenger Hunt (USA)":   "The Addams Family - Pugsley's Scavenger Hunt",
		"Final Fantasy VII (USA) (Disc 1)":                      "Final Fantasy VII",
		"Gran Turismo 2 (Europe) (En,Fr,De,Es,It) (Disc 2) [!]": "Gran Turismo 2",
		"[BIOS] Super Famicom (Japan)":                          "Super Famicom",
		"Aventure, L' (France)":                                 "L'Aventure",
		"Mega Man X":                                            "Mega Man X",
	} {
		if got := BaseTitle(in); got != want {
			t.Errorf("BaseTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVariantFlags(t *testing.T) {
	if !isBIOS("[BIOS] Super Famicom (Japan)") || isBIOS("Super Mario World (USA)") {
		t.Error("isBIOS")
	}
	for _, n := range []string{"X (USA) (Beta)", "X (Japan) (Proto 2)", "X (USA) (Kiosk Demo)", "X (Europe) (Sample)", "X (World) (Program)", "X (USA) (Pirate)", "X (bootleg)", "X (Beta 1)"} {
		if !isUnwanted(n) {
			t.Errorf("isUnwanted(%q) = false", n)
		}
	}
	for _, n := range []string{"X (USA)", "X (Europe) (Rev 1)", "Demolition Man (USA)"} {
		if isUnwanted(n) {
			t.Errorf("isUnwanted(%q) = true", n)
		}
	}
	if k := slugKey("Pokémon - Edición Roja & Azul"); k != "pokemon-edicion-roja-and-azul" {
		t.Errorf("slugKey = %q", k)
	}
	if a, b := slugKey("'97 超少女"), slugKey("'97 別"); a == b || !strings.HasPrefix(a, "97-x") {
		t.Errorf("slugKey non-latin: %q %q", a, b)
	}
}

const snesDAT = `clrmamepro (
	name "Nintendo - Super Nintendo Entertainment System"
)
game (
	name "[BIOS] Super Famicom (Japan)"
	rom ( name "bios.sfc" size 1 crc AAAAAAAA )
)
game (
	name "Super Mario World (Europe)"
	region "Europe"
	rom ( name "Super Mario World (Europe).sfc" size 524288 crc 3C41070F md5 4F17A1A17A098D0A5312703B55AD134B sha1 56265120A74B55260FF7CACC00DA1F21CBCB64F4 )
)
game (
	name "Super Mario World (Europe) (Rev 1)"
	region "Europe"
	rom ( name "Super Mario World (Europe) (Rev 1).sfc" size 524288 crc B47F5F20 md5 7BB0487EACDB78D6635E89D797E5AB74 sha1 46BF36BE1C3A2CE9DE7581323370BD2D891AD5A1 )
)
game (
	name "Super Mario World (USA)"
	region "USA"
	rom ( name "Super Mario World (USA).sfc" size 524288 crc B19ED489 md5 CDD3C8C37322978CA8669B34BC89C804 sha1 6B47BB75D16514B6A476AA0C73A683A2A4C18765 )
)
game (
	name "Super Mario World (USA) (Beta)"
	region "USA"
	rom ( name "Super Mario World (USA) (Beta).sfc" size 524288 crc 12345678 )
)
game (
	name "Legend of Zelda, The - A Link to the Past (USA)"
	region "USA"
	rom ( name "Legend of Zelda, The - A Link to the Past (USA).sfc" size 1048576 crc 777E0BA7 )
)
game (
	name "Zelda no Densetsu - Kamigami no Triforce (Japan) (Proto)"
	region "Japan"
	rom ( name "z.sfc" size 1048576 crc 0000000F )
)
game (
	name "Aero Fighters 2 / Sonic Wings 2 (Japan)"
	rom ( name "a.sfc" size 1 crc 0000000A )
)
`

const snesYear = `clrmamepro ( name "Nintendo - Super Nintendo Entertainment System" )
game (
	comment "Super Mario World (Europe)"
	releaseyear "1992"
	rom ( crc 3C41070F )
)
game (
	comment "Super Mario World (USA)"
	releaseyear "1991"
	rom ( crc B19ED489 )
)
game (
	comment "Legend of Zelda, The - A Link to the Past (USA)"
	releaseyear "1992"
	rom ( crc 777E0BA7 )
)
`

const snesGenre = `clrmamepro ( name "Nintendo - Super Nintendo Entertainment System" )
game (
	comment "Super Mario World (USA)"
	genre "Platform / Action"
	rom ( crc B19ED489 )
)
`

func TestFetch(t *testing.T) {
	files := map[string]string{
		"/metadat/no-intro/Nintendo - Super Nintendo Entertainment System.dat":    snesDAT,
		"/metadat/releaseyear/Nintendo - Super Nintendo Entertainment System.dat": snesYear,
		"/metadat/genre/Nintendo - Super Nintendo Entertainment System.dat":       snesGenre,
		// developer and publisher are missing: a 404 there is not fatal
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("no User-Agent")
		}
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := New(srv.URL + "/")
	games, err := c.Fetch(context.Background(), "snes")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Game{}
	for _, g := range games {
		byID[g.ID] = g
		if g.Entity.Extra["tags"] != "" {
			t.Errorf("%s has tags", g.ID)
		}
	}
	if len(games) != 4 {
		t.Fatalf("got %d games: %v", len(games), byID)
	}

	smw, ok := byID["snes:super-mario-world"]
	if !ok {
		t.Fatalf("no snes:super-mario-world in %v", byID)
	}
	e := smw.Entity
	if e.Kind != core.KindGame || e.Title != "Super Mario World" || e.Year != 1991 || e.IDs["libretro"] != "snes:super-mario-world" {
		t.Errorf("entity = %+v", e)
	}
	if e.Extra["platform"] != "snes" || e.Extra["platforms"] != "snes" || e.Extra["regions"] != "USA, Europe" || e.Extra["genres"] != "Platform, Action" {
		t.Errorf("extra = %v", e.Extra)
	}
	if _, ok := e.Extra["developer"]; ok {
		t.Errorf("developer without metadat: %v", e.Extra)
	}
	if len(smw.ROMs) != 3 {
		t.Fatalf("roms = %+v (the beta must be dropped)", smw.ROMs)
	}
	if r := smw.ROMs[0]; r.CRC != "B19ED489" || r.SHA1 != "6B47BB75D16514B6A476AA0C73A683A2A4C18765" || r.Size != 524288 {
		t.Errorf("first rom = %+v (USA first)", r)
	}

	zelda := byID["snes:the-legend-of-zelda-a-link-to-the-past"]
	if zelda.Entity.Title != "The Legend of Zelda - A Link to the Past" || zelda.Entity.Year != 1992 {
		t.Errorf("zelda = %+v", zelda)
	}
	// a title with only a prototype keeps it
	if p := byID["snes:zelda-no-densetsu-kamigami-no-triforce"]; len(p.ROMs) != 1 || p.Entity.Extra["regions"] != "Japan" {
		t.Errorf("proto-only title = %+v", p)
	}
	aero := byID["snes:aero-fighters-2"]
	if aero.Entity.Title != "Aero Fighters 2" || aero.Entity.Extra["alt_titles"] != "Sonic Wings 2" || aero.Entity.Extra["regions"] != "Japan" {
		t.Errorf("aero = %+v", aero.Entity)
	}
	if _, ok := byID["snes:super-famicom"]; ok {
		t.Error("BIOS entry kept")
	}
}

func TestFetchErrors(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c := New(srv.URL)
	if _, err := c.Fetch(context.Background(), "ps5"); !errors.Is(err, ErrUnknownPlatform) {
		t.Errorf("unknown platform: %v", err)
	}
	if _, err := c.Fetch(context.Background(), "snes"); err == nil {
		t.Error("all DATs missing: no error")
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer bad.Close()
	if _, err := New(bad.URL).Fetch(context.Background(), "gb"); err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("server error: %v", err)
	}
}

func TestSystemsCoverRetroPlatforms(t *testing.T) {
	for _, p := range platform.All {
		if _, ok := Systems[p.Slug]; ok != p.Retro {
			t.Errorf("%s: Retro=%v but has DATs=%v", p.Slug, p.Retro, ok)
		}
	}
	for slug := range Meta {
		if _, ok := Systems[slug]; !ok {
			t.Errorf("Meta has %s without Systems", slug)
		}
	}
}
