// Package platform lists the game platforms arrgo knows: their slug (stored in
// Entity.Extra["platform"] and used as the library folder's parent), display name, the tokens
// release names use for them, their file extensions and their Newznab categories.
package platform

import (
	"path/filepath"
	"strings"
)

// Platform is one game platform.
type Platform struct {
	Slug    string   // stable id: "snes", "ps2", "pc"
	Name    string   // shown in the web and used as the folder name
	Aliases []string // lower-case tokens of release names: "nsw", "ps4", "xbox360"
	Exts    []string // file extensions only this platform uses (".sfc", ".nsp")
	Cats    []int    // Newznab categories (4050 PC games, 1180 PS4...)
	Retro   bool     // cartridge and disc systems covered by No-Intro / Redump DATs
}

// All is every platform, roughly by maker and age. The order is the order of the web lists.
var All = []Platform{
	{Slug: "pc", Name: "PC", Aliases: []string{"pc", "win", "windows", "win32", "win64", "x64"}, Exts: []string{".exe", ".msi"}, Cats: []int{4050, 4000}},
	{Slug: "mac", Name: "Mac", Aliases: []string{"mac", "macos", "osx"}, Exts: []string{".dmg"}, Cats: []int{4030}},
	{Slug: "linux", Name: "Linux", Aliases: []string{"linux"}},
	{Slug: "dos", Name: "DOS", Aliases: []string{"dos", "msdos"}, Retro: true},
	{Slug: "ps1", Name: "PlayStation", Aliases: []string{"ps1", "psx", "psone", "playstation"}, Retro: true},
	{Slug: "ps2", Name: "PlayStation 2", Aliases: []string{"ps2"}, Retro: true},
	{Slug: "ps3", Name: "PlayStation 3", Aliases: []string{"ps3"}, Exts: []string{".pkg"}, Cats: []int{1080}, Retro: true},
	{Slug: "ps4", Name: "PlayStation 4", Aliases: []string{"ps4"}, Cats: []int{1180}},
	{Slug: "ps5", Name: "PlayStation 5", Aliases: []string{"ps5"}},
	{Slug: "psp", Name: "PSP", Aliases: []string{"psp"}, Exts: []string{".cso"}, Cats: []int{1020}, Retro: true},
	{Slug: "psvita", Name: "PS Vita", Aliases: []string{"psv", "vita", "psvita"}, Exts: []string{".vpk"}, Cats: []int{1120}, Retro: true},
	{Slug: "xbox", Name: "Xbox", Aliases: []string{"xbox"}, Cats: []int{1040}, Retro: true},
	{Slug: "x360", Name: "Xbox 360", Aliases: []string{"x360", "xbox360"}, Cats: []int{1050, 1070}, Retro: true},
	{Slug: "xone", Name: "Xbox One", Aliases: []string{"xone", "xboxone", "xb1"}, Cats: []int{1140}},
	{Slug: "xsx", Name: "Xbox Series X|S", Aliases: []string{"xsx", "xbsx", "xboxseries"}},
	{Slug: "switch", Name: "Nintendo Switch", Aliases: []string{"nsw", "switch"}, Exts: []string{".nsp", ".xci", ".nsz", ".xcz"}},
	{Slug: "wiiu", Name: "Wii U", Aliases: []string{"wiiu"}, Exts: []string{".wua", ".wux"}, Cats: []int{1130}, Retro: true},
	{Slug: "wii", Name: "Wii", Aliases: []string{"wii"}, Exts: []string{".wbfs", ".rvz"}, Cats: []int{1030, 1060}, Retro: true},
	{Slug: "gc", Name: "GameCube", Aliases: []string{"ngc", "gamecube", "gc"}, Exts: []string{".gcm"}, Retro: true},
	{Slug: "n64", Name: "Nintendo 64", Aliases: []string{"n64"}, Exts: []string{".n64", ".z64", ".v64"}, Retro: true},
	{Slug: "snes", Name: "Super Nintendo", Aliases: []string{"snes", "sfc", "superfamicom"}, Exts: []string{".sfc", ".smc"}, Retro: true},
	{Slug: "nes", Name: "NES", Aliases: []string{"nes", "famicom"}, Exts: []string{".nes", ".fds"}, Retro: true},
	{Slug: "gb", Name: "Game Boy", Aliases: []string{"gb", "gameboy"}, Exts: []string{".gb"}, Retro: true},
	{Slug: "gbc", Name: "Game Boy Color", Aliases: []string{"gbc"}, Exts: []string{".gbc"}, Retro: true},
	{Slug: "gba", Name: "Game Boy Advance", Aliases: []string{"gba"}, Exts: []string{".gba"}, Retro: true},
	{Slug: "nds", Name: "Nintendo DS", Aliases: []string{"nds"}, Exts: []string{".nds"}, Cats: []int{1010}, Retro: true},
	{Slug: "3ds", Name: "Nintendo 3DS", Aliases: []string{"3ds"}, Exts: []string{".3ds", ".cia"}, Cats: []int{1110}, Retro: true},
	{Slug: "genesis", Name: "Mega Drive - Genesis", Aliases: []string{"genesis", "megadrive", "md", "smd"}, Exts: []string{".md", ".gen", ".smd"}, Retro: true},
	{Slug: "segacd", Name: "Mega-CD - Sega CD", Aliases: []string{"segacd", "megacd"}, Retro: true},
	{Slug: "32x", Name: "Sega 32X", Aliases: []string{"32x"}, Exts: []string{".32x"}, Retro: true},
	{Slug: "sms", Name: "Master System", Aliases: []string{"sms", "mastersystem"}, Exts: []string{".sms"}, Retro: true},
	{Slug: "gg", Name: "Game Gear", Aliases: []string{"gamegear", "gg"}, Exts: []string{".gg"}, Retro: true},
	{Slug: "saturn", Name: "Saturn", Aliases: []string{"saturn"}, Retro: true},
	{Slug: "dreamcast", Name: "Dreamcast", Aliases: []string{"dreamcast", "dc"}, Exts: []string{".gdi", ".cdi"}, Retro: true},
	{Slug: "pce", Name: "PC Engine - TurboGrafx-16", Aliases: []string{"pce", "tg16", "pcengine", "turbografx"}, Exts: []string{".pce"}, Retro: true},
	{Slug: "neogeo", Name: "Neo Geo", Aliases: []string{"neogeo"}, Retro: true},
	{Slug: "ngp", Name: "Neo Geo Pocket", Aliases: []string{"ngp", "ngpc"}, Exts: []string{".ngp", ".ngc"}, Retro: true},
	{Slug: "arcade", Name: "Arcade", Aliases: []string{"arcade", "mame", "fbneo"}, Retro: true},
	{Slug: "atari2600", Name: "Atari 2600", Aliases: []string{"atari2600", "a2600"}, Exts: []string{".a26"}, Retro: true},
	{Slug: "atari7800", Name: "Atari 7800", Aliases: []string{"atari7800", "a7800"}, Exts: []string{".a78"}, Retro: true},
	{Slug: "lynx", Name: "Atari Lynx", Aliases: []string{"lynx"}, Exts: []string{".lnx"}, Retro: true},
	{Slug: "jaguar", Name: "Atari Jaguar", Aliases: []string{"jaguar"}, Exts: []string{".j64"}, Retro: true},
	{Slug: "3do", Name: "3DO", Aliases: []string{"3do"}, Retro: true},
	{Slug: "ws", Name: "WonderSwan", Aliases: []string{"wonderswan", "wsc"}, Exts: []string{".ws", ".wsc"}, Retro: true},
	{Slug: "amiga", Name: "Amiga", Aliases: []string{"amiga"}, Exts: []string{".adf", ".ipf"}, Retro: true},
	{Slug: "c64", Name: "Commodore 64", Aliases: []string{"c64"}, Exts: []string{".d64", ".t64", ".prg"}, Retro: true},
	{Slug: "msx", Name: "MSX", Aliases: []string{"msx", "msx2"}, Exts: []string{".mx1", ".mx2"}, Retro: true},
	{Slug: "zx", Name: "ZX Spectrum", Aliases: []string{"zxspectrum", "spectrum", "zx"}, Exts: []string{".tzx", ".tap", ".z80"}, Retro: true},
}

// ImageExts are disc and cartridge image extensions several platforms share: a file with one
// is a full image, the platform comes from elsewhere.
var ImageExts = map[string]bool{".iso": true, ".cue": true, ".bin": true, ".chd": true, ".img": true, ".mdf": true,
	".mds": true, ".nrg": true, ".ccd": true, ".sub": true, ".rom": true, ".xiso": true}

// BySlug returns a platform by slug.
func BySlug(slug string) (Platform, bool) {
	for _, p := range All {
		if p.Slug == slug {
			return p, true
		}
	}
	return Platform{}, false
}

// Name returns the display name of a slug (the slug itself when unknown).
func Name(slug string) string {
	if p, ok := BySlug(slug); ok {
		return p.Name
	}
	return slug
}

// ByAlias returns the platform a release-name token names ("NSW" → switch).
func ByAlias(token string) (Platform, bool) {
	t := strings.ToLower(strings.Trim(token, "[](). -_"))
	for _, p := range All {
		for _, a := range p.Aliases {
			if a == t {
				return p, true
			}
		}
	}
	return Platform{}, false
}

// ByName returns the platform with a display name or slug ("Super Nintendo", "snes"),
// ignoring case: library folders are named after platforms.
func ByName(name string) (Platform, bool) {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range All {
		if strings.ToLower(p.Name) == n || p.Slug == n {
			return p, true
		}
	}
	return ByAlias(n)
}

// ByExt returns the platform only it uses a file extension for (".sfc" → snes).
func ByExt(name string) (Platform, bool) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		return Platform{}, false
	}
	for _, p := range All {
		for _, e := range p.Exts {
			if e == ext {
				return p, true
			}
		}
	}
	return Platform{}, false
}

// ByCategory returns the platform of a Newznab category (0 = none).
func ByCategory(cat int) (Platform, bool) {
	for _, p := range All {
		for _, c := range p.Cats {
			if c == cat {
				return p, true
			}
		}
	}
	return Platform{}, false
}

// GameFile reports a file that belongs to a game: a known platform or image extension, or
// any file of an installer folder. Release junk (.nfo, .sfv, .url, samples) is not.
func GameFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".nfo", ".sfv", ".url", ".md5", ".sha1", ".torrent", ".diz", ".lnk":
		return false
	}
	return !strings.HasPrefix(strings.ToLower(filepath.Base(name)), "sample")
}
