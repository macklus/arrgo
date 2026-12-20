package libretro

// Systems lists, per platform slug (internal/media/platform), the DATs of libretro-database whose
// entries become games and ROM hashes: No-Intro (metadat/no-intro) for cartridges and digital
// releases, Redump (metadat/redump) for discs, and libretro's own DATs (dat/) where neither
// covers the platform (DOS, Amiga WHDLoad, ZX Spectrum, Neo Geo, Wii U discs). Arcade uses the
// FinalBurn Neo DAT (about 2 MB) rather than MAME's (about 7 MB, and versioned per core).
// Paths are relative to Client.BaseURL.
var Systems = map[string][]string{
	"dos":       {"dat/DOS.dat"},
	"ps1":       {"metadat/redump/Sony - PlayStation.dat"},
	"ps2":       {"metadat/redump/Sony - PlayStation 2.dat"},
	"ps3":       {"metadat/redump/Sony - PlayStation 3.dat", "metadat/no-intro/Sony - PlayStation 3 (PSN).dat"},
	"psp":       {"metadat/redump/Sony - PlayStation Portable.dat", "metadat/no-intro/Sony - PlayStation Portable.dat", "metadat/no-intro/Sony - PlayStation Portable (PSN).dat"},
	"psvita":    {"metadat/no-intro/Sony - PlayStation Vita.dat"},
	"xbox":      {"metadat/redump/Microsoft - Xbox.dat"},
	"x360":      {"metadat/redump/Microsoft - Xbox 360.dat", "metadat/no-intro/Microsoft - Xbox 360.dat", "metadat/no-intro/Microsoft - Xbox 360 (Digital).dat"},
	"wiiu":      {"dat/Nintendo - Wii U.dat", "metadat/no-intro/Nintendo - Wii U (Digital).dat"},
	"wii":       {"metadat/redump/Nintendo - Wii.dat", "metadat/no-intro/Nintendo - Wii (Digital).dat"},
	"gc":        {"metadat/redump/Nintendo - GameCube.dat"},
	"n64":       {"metadat/no-intro/Nintendo - Nintendo 64.dat", "metadat/no-intro/Nintendo - Nintendo 64DD.dat"},
	"snes":      {"metadat/no-intro/Nintendo - Super Nintendo Entertainment System.dat"},
	"nes":       {"metadat/no-intro/Nintendo - Nintendo Entertainment System.dat", "metadat/no-intro/Nintendo - Family Computer Disk System.dat"},
	"gb":        {"metadat/no-intro/Nintendo - Game Boy.dat"},
	"gbc":       {"metadat/no-intro/Nintendo - Game Boy Color.dat"},
	"gba":       {"metadat/no-intro/Nintendo - Game Boy Advance.dat"},
	"nds":       {"metadat/no-intro/Nintendo - Nintendo DS.dat", "metadat/no-intro/Nintendo - Nintendo DSi.dat"},
	"3ds":       {"metadat/no-intro/Nintendo - Nintendo 3DS.dat", "metadat/no-intro/Nintendo - New Nintendo 3DS.dat", "metadat/no-intro/Nintendo - Nintendo 3DS (Digital).dat"},
	"genesis":   {"metadat/no-intro/Sega - Mega Drive - Genesis.dat"},
	"segacd":    {"metadat/redump/Sega - Mega-CD - Sega CD.dat"},
	"32x":       {"metadat/no-intro/Sega - 32X.dat"},
	"sms":       {"metadat/no-intro/Sega - Master System - Mark III.dat"},
	"gg":        {"metadat/no-intro/Sega - Game Gear.dat"},
	"saturn":    {"metadat/redump/Sega - Saturn.dat"},
	"dreamcast": {"metadat/redump/Sega - Dreamcast.dat"},
	"pce":       {"metadat/no-intro/NEC - PC Engine - TurboGrafx 16.dat", "metadat/no-intro/NEC - PC Engine SuperGrafx.dat", "metadat/redump/NEC - PC Engine CD - TurboGrafx-CD.dat"},
	"neogeo":    {"dat/SNK - Neo Geo.dat", "metadat/redump/SNK - Neo Geo CD.dat"},
	"ngp":       {"metadat/no-intro/SNK - Neo Geo Pocket.dat", "metadat/no-intro/SNK - Neo Geo Pocket Color.dat"},
	"arcade":    {"metadat/fbneo-split/FBNeo - Arcade Games.dat"},
	"atari2600": {"metadat/no-intro/Atari - 2600.dat"},
	"atari7800": {"metadat/no-intro/Atari - 7800.dat"},
	"lynx":      {"metadat/no-intro/Atari - Lynx.dat"},
	"jaguar":    {"metadat/no-intro/Atari - Jaguar.dat", "metadat/redump/Atari - Jaguar CD.dat"},
	"3do":       {"metadat/redump/The 3DO Company - 3DO.dat"},
	"ws":        {"metadat/no-intro/Bandai - WonderSwan.dat", "metadat/no-intro/Bandai - WonderSwan Color.dat"},
	"amiga":     {"metadat/no-intro/Commodore - Amiga.dat", "dat/Commodore - Amiga.dat"},
	"c64":       {"metadat/no-intro/Commodore - 64.dat"},
	"msx":       {"metadat/no-intro/Microsoft - MSX.dat", "metadat/no-intro/Microsoft - MSX2.dat"},
	"zx":        {"dat/Sinclair - ZX Spectrum.dat", "metadat/no-intro/Sinclair - ZX Spectrum +3.dat"},
}

// Meta lists, per platform slug, the files that only add details to the Systems entries:
// libretro's metadat/releaseyear, developer, publisher and genre (keyed by ROM crc or serial,
// with the No-Intro name as comment) and the rich libretro DATs (keyed by serial or crc, with a
// synopsis). Missing values are taken from the first file that has them.
var Meta = map[string][]string{
	"ps1":       {"metadat/Sony - PlayStation.dat"},
	"ps2":       {"metadat/Sony - PlayStation 2.dat"},
	"ps3":       {"dat/Sony - PlayStation 3.dat"},
	"psp":       join(meta("Sony - PlayStation Portable", "releaseyear", "publisher", "genre"), "metadat/Sony - PlayStation Portable.dat"),
	"wii":       {"dat/Nintendo - Wii.dat"},
	"gc":        {"dat/Nintendo - GameCube.dat"},
	"n64":       meta4("Nintendo - Nintendo 64", "Nintendo - Nintendo 64DD"),
	"snes":      meta4("Nintendo - Super Nintendo Entertainment System"),
	"nes":       meta4("Nintendo - Nintendo Entertainment System", "Nintendo - Family Computer Disk System"),
	"gb":        meta4("Nintendo - Game Boy"),
	"gbc":       meta4("Nintendo - Game Boy Color"),
	"gba":       meta4("Nintendo - Game Boy Advance"),
	"nds":       join(meta4("Nintendo - Nintendo DS"), "dat/Nintendo - Nintendo DS.dat"),
	"3ds":       join(meta("Nintendo - Nintendo 3DS", "developer", "publisher", "genre"), "dat/Nintendo - Nintendo 3DS.dat"),
	"genesis":   meta4("Sega - Mega Drive - Genesis"),
	"32x":       meta4("Sega - 32X"),
	"sms":       meta4("Sega - Master System - Mark III"),
	"gg":        meta4("Sega - Game Gear"),
	"dreamcast": meta("Sega - Dreamcast", "developer"),
	"pce":       meta4("NEC - PC Engine - TurboGrafx 16", "NEC - PC Engine SuperGrafx", "NEC - PC Engine CD - TurboGrafx-CD"),
	"ngp":       meta4("SNK - Neo Geo Pocket", "SNK - Neo Geo Pocket Color"),
	"atari2600": meta4("Atari - 2600"),
	"atari7800": meta4("Atari - 7800"),
	"lynx":      meta4("Atari - Lynx"),
	"jaguar":    meta4("Atari - Jaguar"),
	"ws":        meta4("Bandai - WonderSwan", "Bandai - WonderSwan Color"),
	"msx":       meta4("Microsoft - MSX", "Microsoft - MSX2"),
	"zx":        meta4("Sinclair - ZX Spectrum +3"),
}

// meta returns metadat/<kind>/<system>.dat for each kind.
func meta(system string, kinds ...string) []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, "metadat/"+k+"/"+system+".dat")
	}
	return out
}

// meta4 returns the releaseyear, developer, publisher and genre metadat files of systems.
func meta4(systems ...string) []string {
	var out []string
	for _, s := range systems {
		out = append(out, meta(s, "releaseyear", "developer", "publisher", "genre")...)
	}
	return out
}

func join(a []string, b ...string) []string { return append(a, b...) }
