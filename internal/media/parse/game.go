package parse

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/platform"
)

// Game qualities, lowest first (quality.GameScale): a release missing content (Rip), a
// compressed but complete installer (Repack), a scene release (Scene), a full disc or
// cartridge image (Image), an untouched DRM-free installer (DRM-free, GOG) and an image whose
// hash matches a No-Intro / Redump DAT (Verified, set on import).
const (
	GameRip      = "Rip"
	GameRepack   = "Repack"
	GameScene    = "Scene"
	GameImage    = "Image"
	GameDRMFree  = "DRM-free"
	GameVerified = "Verified"
)

// pcGroups are groups that only release PC games: a release of theirs is a PC game even
// without a platform tag. repackGroups compress installers.
var (
	pcGroups = map[string]bool{"rune": true, "tenoke": true, "flt": true, "fairlight": true, "codex": true, "skidrow": true,
		"plaza": true, "razor1911": true, "doge": true, "tinyiso": true, "darksiders": true, "empress": true, "reloaded": true,
		"prophet": true, "hoodlum": true, "simplex": true, "chronos": true, "goldberg": true, "ali213": true, "cpy": true,
		"hi2u": true, "rld": true, "anomaly": true, "voksi": true, "i_know": true, "0xdeadc0de": true, "deviance": true,
		"razordox": true, "postmortem": true, "unleashed": true, "gog": true}
	repackGroups = map[string]bool{"fitgirl": true, "dodi": true, "elamigos": true, "kaos": true, "xatab": true,
		"masquerade": true, "darck": true, "corepack": true}
)

var (
	reGameTags    = regexp.MustCompile(`\(([^)]*)\)|\[([^\]]*)\]`)
	reGameVersion = regexp.MustCompile(`(?i)^(v\d[\w.\-]*|build\d*|b\d{4,})$`)
	reGameYear    = regexp.MustCompile(`^(19[7-9]\d|20[0-4]\d)$`)
	reGameMulti   = regexp.MustCompile(`(?i)^multi\d*$`)
	reGameArticle = regexp.MustCompile(`^(.+?), (The|A|An|Le|La|Les|Der|Die|Das|El|Il)( - .*)?$`)
	reGameRegion  = regexp.MustCompile(`(?i)^(usa|europe|japan|world|asia|korea|china|brazil|australia|germany|france|spain|italy|uk|canada|netherlands|sweden|russia|taiwan|hong kong|unknown)(,\s*[a-z ]+)*$`)
	reGameLangs   = regexp.MustCompile(`^[A-Z][a-z](\+[A-Z][a-z])?(,[A-Z][a-z](\+[A-Z][a-z])?)+$`)
	reGameDisc    = regexp.MustCompile(`(?i)^(disc|disk|cd)\s*\d+`)
	// stop words end the title of a scene name.
	gameStops = map[string]bool{"update": true, "dlc": true, "patch": true, "crackfix": true, "hotfix": true, "trainer": true,
		"repack": true, "proper": true, "rip": true, "incl": true, "readnfo": true, "internal": true, "pal": true, "ntsc": true,
		"ntsc-u": true, "ntsc-j": true, "usa": true, "eur": true, "jpn": true, "region": true, "free": true, "nsp": true, "xci": true,
		"iso": true, "gog": true, "steamrip": true, "linux": true, "macos": true}
	gameArchives = map[string]bool{".zip": true, ".7z": true, ".rar": true}
)

// gameExt reports an extension of a game file (platform, image or archive), which is
// stripped from the name and may tell the platform.
func gameExt(raw string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(raw))
	if ext == "" || strings.ContainsAny(ext, " ") || len(ext) > 6 {
		return "", false
	}
	if gameArchives[ext] || platform.ImageExts[ext] {
		return ext, true
	}
	if _, ok := platform.ByExt(raw); ok {
		return ext, true
	}
	return "", false
}

// platformToken reports a release-name token that names a platform: scene tags are upper
// case (NSW, PS4) or carry a digit (Xbox360, 3DS), which keeps titles such as "Big Mac" or
// "DC Universe" apart.
func platformToken(tok string) (platform.Platform, bool) {
	p, ok := platform.ByAlias(tok)
	if !ok {
		return p, false
	}
	if tok == strings.ToUpper(tok) || strings.ContainsAny(tok, "0123456789") {
		return p, true
	}
	return p, false
}

// Game parses a game release or file name: scene ("Elden.Ring-RUNE",
// "Super.Mario.Odyssey.NSW-VENOM"), repacks ("Hades [FitGirl Repack]"), GOG
// ("hades_v1.38290_gog"), and No-Intro / Redump names ("Legend of Zelda, The - A Link to the
// Past (USA).sfc", "Final Fantasy VII (USA) (Disc 1).cue").
func Game(raw string) (core.Parsed, bool) { return GameIn(raw, 0) }

// GameIn is Game with a Newznab category hint (4050 PC, 1180 PS4...).
func GameIn(raw string, category int) (core.Parsed, bool) {
	p := core.Parsed{Kind: core.KindGame}
	name := strings.TrimSpace(raw)
	if ext, ok := gameExt(name); ok {
		if pl, ok := platform.ByExt(name); ok {
			p.Platform = pl.Slug
		}
		name = strings.TrimSpace(name[:len(name)-len(ext)])
		if !gameArchives[ext] {
			p.Quality = GameImage // a disc or cartridge image
		}
	}
	low := strings.ToLower(name)
	quality := func(q string) {
		if p.Quality == "" || q == GameDRMFree || q == GameRepack || q == GameRip {
			p.Quality = q
		}
	}
	noIntro := false
	// Tags in parentheses or brackets: regions, languages, discs, platforms, repackers.
	for _, m := range reGameTags.FindAllStringSubmatch(name, -1) {
		tag := strings.TrimSpace(m[1] + m[2])
		tl := strings.ToLower(tag)
		switch {
		case reGameRegion.MatchString(tag):
			noIntro = true
		case reGameLangs.MatchString(tag):
			p.Lang = "multi"
		case reGameYear.MatchString(tag):
			p.Year, _ = strconv.Atoi(tag)
		case strings.Contains(tl, "gog"):
			quality(GameDRMFree)
		case strings.Contains(tl, "repack") || repackGroups[strings.Fields(tl + " x")[0]]:
			quality(GameRepack)
			p.Group = strings.Fields(tag + " x")[0]
		case reGameDisc.MatchString(tag):
		default:
			if pl, ok := platform.ByAlias(tag); ok && p.Platform == "" {
				p.Platform = pl.Slug
			}
		}
	}
	if i := strings.IndexAny(name, "(["); i > 0 && strings.Contains(strings.TrimSpace(name[:i]), " ") {
		// "Title (USA) (Disc 1)", "Title [FitGirl Repack]": the title is before the tags.
		p.Title = gameTitle(name[:i])
		if g := Group(name); g != "" && p.Group == "" {
			p.Group = g
		}
	} else {
		p.Title = sceneGame(name, &p)
	}
	if noIntro && p.Quality == "" {
		p.Quality = GameImage
	}
	g := strings.ToLower(p.Group)
	switch {
	case strings.Contains(low, "gog"):
		quality(GameDRMFree)
	case repackGroups[g]:
		quality(GameRepack)
	case pcGroups[g] && p.Quality == "":
		p.Quality = GameScene
	}
	if p.Platform == "" {
		if pl, ok := platform.ByCategory(category); ok {
			p.Platform = pl.Slug
		}
	}
	if p.Platform == "" && (pcGroups[g] || repackGroups[g] || p.Quality == GameDRMFree || p.Quality == GameRepack) {
		p.Platform = "pc"
	}
	if p.Quality == "" && p.Group != "" && p.Platform != "" && p.Platform != "pc" && p.Platform != "mac" && p.Platform != "linux" {
		p.Quality = GameImage // console scene releases are full images
	}
	if p.Lang == "" {
		p.Lang = Language(Clean(name))
	}
	return p, p.Title != ""
}

// sceneGame reads a scene name: dots or underscores between words, "-GROUP" at the end,
// and the title up to the first platform, version, year or flag token.
func sceneGame(name string, p *core.Parsed) string {
	t := reGameTags.ReplaceAllString(name, " ")
	if i := strings.LastIndex(t, "-"); i > 0 && i < len(t)-1 && !strings.ContainsAny(t[i+1:], " ._") {
		p.Group = strings.TrimSpace(t[i+1:])
		t = t[:i]
	}
	t = strings.NewReplacer(".", " ", "_", " ").Replace(t)
	var words []string
	for _, tok := range strings.Fields(t) {
		tl := strings.ToLower(tok)
		if len(words) > 0 {
			if pl, ok := platformToken(tok); ok {
				if p.Platform == "" {
					p.Platform = pl.Slug
				}
				break
			}
			if reGameYear.MatchString(tok) {
				p.Year, _ = strconv.Atoi(tok)
				break
			}
			if reGameVersion.MatchString(tok) || reGameMulti.MatchString(tok) || gameStops[tl] {
				switch {
				case reGameMulti.MatchString(tok):
					p.Lang = "multi"
				case tl == "rip" || tl == "steamrip":
					p.Quality = GameRip
				case tl == "proper" || tl == "repack" && !repackGroups[strings.ToLower(p.Group)]:
					p.Proper = true
				}
				break
			}
		}
		words = append(words, tok)
	}
	return gameTitle(strings.Join(words, " "))
}

// gameTitle tidies a title and moves No-Intro's trailing article back to the front
// ("Legend of Zelda, The - A Link to the Past" → "The Legend of Zelda - A Link to the Past").
func gameTitle(t string) string {
	t = strings.TrimSpace(reSpaces.ReplaceAllString(t, " "))
	t = strings.TrimRight(t, " -_.")
	if m := reGameArticle.FindStringSubmatch(t); m != nil {
		t = m[2] + " " + m[1] + m[3]
	}
	return t
}
