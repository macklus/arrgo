package parse

import "testing"

func TestGame(t *testing.T) {
	for raw, want := range map[string]struct{ title, platform, quality, group string }{
		"Elden.Ring.Shadow.of.the.Erdtree-RUNE":                             {"Elden Ring Shadow of the Erdtree", "pc", GameScene, "RUNE"},
		"Baldurs.Gate.3.Update.v4.1.1-RUNE":                                 {"Baldurs Gate 3", "pc", GameScene, "RUNE"},
		"Super.Mario.Odyssey.NSW-VENOM":                                     {"Super Mario Odyssey", "switch", GameImage, "VENOM"},
		"God.of.War.PS4-DUPLEX":                                             {"God of War", "ps4", GameImage, "DUPLEX"},
		"Halo.3.XBOX360-STRANGE":                                            {"Halo 3", "x360", GameImage, "STRANGE"},
		"The Witcher 3 Wild Hunt GOTY [FitGirl Repack]":                     {"The Witcher 3 Wild Hunt GOTY", "pc", GameRepack, "FitGirl"},
		"Cyberpunk 2077: Ultimate Edition (v2.12 + All DLCs) [DODI Repack]": {"Cyberpunk 2077: Ultimate Edition", "pc", GameRepack, "DODI"},
		"Hades (v1.38290) [GOG]":                                            {"Hades", "pc", GameDRMFree, ""},
		"hades_v1.38290_gog":                                                {"hades", "pc", GameDRMFree, ""},
		"Super Mario World (USA).sfc":                                       {"Super Mario World", "snes", GameImage, ""},
		"Legend of Zelda, The - A Link to the Past (USA).zip":               {"The Legend of Zelda - A Link to the Past", "", GameImage, ""},
		"Pokemon - Emerald Version (USA, Europe).gba":                       {"Pokemon - Emerald Version", "gba", GameImage, ""},
		"Final Fantasy VII (USA) (Disc 1).cue":                              {"Final Fantasy VII", "", GameImage, ""},
		"Gran Turismo 4 (USA) (PS2)":                                        {"Gran Turismo 4", "ps2", GameImage, ""},
		"Tetris (World).gb":                                                 {"Tetris", "gb", GameImage, ""},
		"Big.Mac.Simulator-TENOKE":                                          {"Big Mac Simulator", "pc", GameScene, "TENOKE"},
		"Stardew.Valley.v1.6.8.MULTi12-SteamRip":                            {"Stardew Valley", "", "", "SteamRip"},
	} {
		p, ok := Game(raw)
		if !ok || p.Title != want.title || p.Platform != want.platform || p.Quality != want.quality || p.Group != want.group {
			t.Errorf("%s:\n got %q %q %q %q\nwant %q %q %q %q", raw, p.Title, p.Platform, p.Quality, p.Group,
				want.title, want.platform, want.quality, want.group)
		}
	}
	if p, _ := Game("Baldurs.Gate.3.MULTi14-RUNE"); p.Lang != "multi" {
		t.Errorf("MULTi: %q", p.Lang)
	}
	if p, _ := GameIn("Some Game", 1180); p.Platform != "ps4" {
		t.Errorf("category hint: %q", p.Platform)
	}
}
