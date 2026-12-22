package wikidata

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
)

// DefaultAPIURL is the Wikidata MediaWiki API (wbsearchentities).
const DefaultAPIURL = "https://www.wikidata.org/w/api.php"

// GamesInfo describes the games search provider for Settings → Metadata providers.
var GamesInfo = catalog.Info{
	Name:  "wikidata-games",
	Label: "Wikidata (games)",
	Kinds: []core.MediaKind{core.KindGame},
	Role:  catalog.RoleSearch,
	About: "Finds video games on every platform, from retro consoles to PS5, Switch and Xbox Series, with release date, platforms, developer, publisher, genres, cover and Steam and IGDB ids.",
	Terms: "No key needed. Data is CC0. The public query service limits each client to 60 s of query time per minute and 5 parallel queries; arrgo sends at most one call per second.",
}

// platformQIDs maps Wikidata platform items (P400 values) to arrgo platform slugs
// (internal/media/platform). Checked against Wikidata; unknown platforms are ignored.
var platformQIDs = map[string]string{
	"Q1406":      "pc",        // Microsoft Windows
	"Q751046":    "pc",        // IBM PC compatible
	"Q202712":    "pc",        // IBM Personal Computer
	"Q14116":     "mac",       // macOS
	"Q13522376":  "mac",       // classic Mac OS
	"Q43627":     "mac",       // Mac operating system
	"Q75687":     "mac",       // Mac
	"Q388":       "linux",     // Linux
	"Q170434":    "dos",       // DOS
	"Q47604":     "dos",       // MS-DOS
	"Q10677":     "ps1",       // PlayStation
	"Q10680":     "ps2",       // PlayStation 2
	"Q10683":     "ps3",       // PlayStation 3
	"Q5014725":   "ps4",       // PlayStation 4
	"Q63184502":  "ps5",       // PlayStation 5
	"Q170325":    "psp",       // PlayStation Portable
	"Q188808":    "psvita",    // PlayStation Vita
	"Q132020":    "xbox",      // Xbox
	"Q48263":     "x360",      // Xbox 360
	"Q13361286":  "xone",      // Xbox One
	"Q98973368":  "xsx",       // Xbox Series X and Series S
	"Q64513817":  "xsx",       // Xbox Series X
	"Q19610114":  "switch",    // Nintendo Switch
	"Q56942":     "wiiu",      // Wii U
	"Q8079":      "wii",       // Wii
	"Q182172":    "gc",        // Nintendo GameCube
	"Q184839":    "n64",       // Nintendo 64
	"Q183259":    "snes",      // Super Nintendo Entertainment System
	"Q172742":    "nes",       // Nintendo Entertainment System
	"Q491640":    "nes",       // Family Computer
	"Q135321":    "nes",       // Famicom Disk System
	"Q186437":    "gb",        // Game Boy
	"Q203992":    "gbc",       // Game Boy Color
	"Q188642":    "gba",       // Game Boy Advance
	"Q170323":    "nds",       // Nintendo DS
	"Q637178":    "nds",       // Nintendo DSi
	"Q203597":    "3ds",       // Nintendo 3DS
	"Q17679679":  "3ds",       // New Nintendo 3DS
	"Q10676":     "genesis",   // Sega Genesis/Mega Drive
	"Q1047516":   "segacd",    // Sega CD/Mega CD
	"Q1063978":   "32x",       // Sega 32X
	"Q209868":    "sms",       // Sega Master System
	"Q751719":    "gg",        // Game Gear
	"Q200912":    "saturn",    // Sega Saturn
	"Q184198":    "dreamcast", // Dreamcast
	"Q1057377":   "pce",       // TurboGrafx-16 / PC Engine
	"Q10854461":  "pce",       // TurboGrafx-CD
	"Q202375":    "pce",       // PC Engine SuperGrafx
	"Q1054350":   "neogeo",    // Neo Geo
	"Q64428080":  "neogeo",    // Neo Geo AES
	"Q3338058":   "neogeo",    // Neo Geo MVS
	"Q2703883":   "neogeo",    // Neo Geo CD
	"Q939881":    "ngp",       // Neo Geo Pocket
	"Q1977455":   "ngp",       // Neo Geo Pocket Color
	"Q192851":    "arcade",    // arcade video game machine
	"Q206261":    "atari2600", // Atari 2600
	"Q753600":    "atari7800", // Atari 7800
	"Q753657":    "lynx",      // Atari Lynx
	"Q650601":    "jaguar",    // Atari Jaguar
	"Q229429":    "3do",       // 3DO
	"Q1065792":   "ws",        // WonderSwan
	"Q1048035":   "ws",        // WonderSwan Color
	"Q100047":    "amiga",     // Commodore Amiga
	"Q471094":    "amiga",     // Amiga 1200
	"Q695161":    "amiga",     // Amiga CD32
	"Q99775":     "c64",       // Commodore 64
	"Q853547":    "msx",       // MSX
	"Q11232203":  "msx",       // MSX 2
	"Q23882":     "zx",        // ZX Spectrum
	"Q122761124": "",          // Nintendo Switch 2: no slug yet, listed so it is not mistaken for Switch
}

// notGames are classes of items that are video games for Wikidata but not something to
// download on their own: downloadable content, expansions and demos.
var notGames = []string{"Q1066707", "Q209163", "Q107466928", "Q1755420"}

var qidRE = regexp.MustCompile(`^Q[1-9][0-9]{0,11}$`)

// GameClient is the Wikidata games search provider: wbsearchentities finds candidates and
// one SPARQL query keeps the video games and reads their details.
type GameClient struct {
	BaseURL string // SPARQL endpoint
	APIURL  string // MediaWiki API
	G       *catalog.JSONGetter
}

// NewGames returns a games client sending at most one call per second. base is the SPARQL
// endpoint ("" = DefaultURL); the service needs no key.
func NewGames(base string, cache catalog.Cache, _ catalog.Creds) *GameClient {
	if base == "" {
		base = DefaultURL
	}
	return &GameClient{BaseURL: base, APIURL: DefaultAPIURL,
		G: &catalog.JSONGetter{Name: GamesInfo.Name, Cache: cache, Interval: time.Second}}
}

var (
	_ core.MetadataProvider = (*GameClient)(nil)
	_ core.IDKeyer          = (*GameClient)(nil)
)

func (c *GameClient) Name() string            { return GamesInfo.Name }
func (c *GameClient) Kinds() []core.MediaKind { return GamesInfo.Kinds }

// IDKey is "wikidata": ids are QIDs ("Q12345").
func (c *GameClient) IDKey() string { return "wikidata" }

// gameQuery reads, one row per value, the details of the given items that are video games.
func gameQuery(qids []string) string {
	return `SELECT ?item ?k ?v WHERE {
  VALUES ?item { wd:` + strings.Join(qids, " wd:") + ` }
  ?item wdt:P31/wdt:P279* wd:Q7889 .
  FILTER NOT EXISTS { ?item wdt:P31/wdt:P279* ?no . VALUES ?no { wd:` + strings.Join(notGames, " wd:") + ` } }
  {
    { ?item rdfs:label ?v . FILTER(LANG(?v) = "en") BIND("label" AS ?k) }
    UNION { ?item rdfs:label ?v . FILTER(LANG(?v) = "mul") BIND("label_mul" AS ?k) }
    UNION { ?item skos:altLabel ?v . FILTER(LANG(?v) = "en") BIND("alias" AS ?k) }
    UNION { ?item p:P577 ?st . ?st wikibase:rank ?r . FILTER(?r != wikibase:DeprecatedRank)
            ?st psv:P577 ?tv . ?tv wikibase:timeValue ?t ; wikibase:timePrecision ?pr .
            BIND(CONCAT(STR(?t), "#", STR(?pr)) AS ?v) BIND("date" AS ?k) }
    UNION { ?item wdt:P400 ?p . BIND(STR(?p) AS ?v) BIND("platform" AS ?k) }
    UNION { VALUES (?prop ?k) { (wdt:P178 "developer") (wdt:P123 "publisher") (wdt:P136 "genre") }
            ?item ?prop ?x .
            OPTIONAL { ?x rdfs:label ?en . FILTER(LANG(?en) = "en") }
            OPTIONAL { ?x rdfs:label ?mul . FILTER(LANG(?mul) = "mul") }
            BIND(COALESCE(?en, ?mul) AS ?v) }
    UNION { ?item wdt:P1733 ?v . BIND("steam" AS ?k) }
    UNION { ?item wdt:P5794 ?v . BIND("igdb" AS ?k) }
    UNION { ?item wdt:P18 ?img . BIND(STR(?img) AS ?v) BIND("image" AS ?k) }
  }
}`
}

type gameRows struct {
	Results struct {
		Bindings []struct {
			Item struct {
				Value string `json:"value"`
			} `json:"item"`
			K struct {
				Value string `json:"value"`
			} `json:"k"`
			V struct {
				Value string `json:"value"`
			} `json:"v"`
		} `json:"bindings"`
	} `json:"results"`
}

// game gathers the rows of one item.
type game struct {
	qid, label, labelMul       string
	date                       string // earliest P577, "YYYY-MM-DD"
	prec                       int    // its precision (11 = day, 10 = month, 9 = year)
	steam, igdb, image         string
	aliases, platforms         []string
	developers, publishers, gs []string
}

func lastSegment(s string) string { return s[strings.LastIndex(s, "/")+1:] }

func addUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// details runs the SPARQL query for qids and returns the games found, by QID.
func (c *GameClient) details(ctx context.Context, qids []string, ttl time.Duration) (map[string]*game, error) {
	u := c.BaseURL + "?format=json&query=" + url.QueryEscape(gameQuery(qids))
	b, err := c.G.GetRaw(ctx, u, "application/sparql-results+json", ttl)
	if err != nil {
		return nil, err
	}
	var res gameRows
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, fmt.Errorf("%s: %w", GamesInfo.Name, err)
	}
	games := map[string]*game{}
	for _, row := range res.Results.Bindings {
		qid := lastSegment(row.Item.Value)
		v := strings.TrimSpace(row.V.Value)
		if qid == "" || v == "" {
			continue
		}
		g := games[qid]
		if g == nil {
			g = &game{qid: qid}
			games[qid] = g
		}
		switch row.K.Value {
		case "label":
			g.label = v
		case "label_mul":
			g.labelMul = v
		case "alias":
			g.aliases = addUnique(g.aliases, v)
		case "date":
			t, p, _ := strings.Cut(v, "#")
			prec, _ := strconv.Atoi(p)
			t = strings.TrimPrefix(t, "+")
			if len(t) < 10 || prec < 9 {
				continue
			}
			if d := t[:10]; g.date == "" || d < g.date {
				g.date, g.prec = d, prec
			}
		case "platform":
			if slug := platformQIDs[lastSegment(v)]; slug != "" {
				g.platforms = addUnique(g.platforms, slug)
			}
		case "developer":
			g.developers = addUnique(g.developers, v)
		case "publisher":
			g.publishers = addUnique(g.publishers, v)
		case "genre":
			g.gs = addUnique(g.gs, v)
		case "steam":
			if g.steam == "" {
				g.steam = v
			}
		case "igdb":
			if g.igdb == "" {
				g.igdb = v
			}
		case "image":
			if g.image == "" {
				g.image = posterURL(v)
			}
		}
	}
	return games, nil
}

// posterURL turns a P18 value (a Special:FilePath URL) into a 600 px wide image URL.
func posterURL(v string) string {
	const fp = "Special:FilePath/"
	i := strings.Index(v, fp)
	if i < 0 {
		return ""
	}
	return "https://commons.wikimedia.org/wiki/Special:FilePath/" + v[i+len(fp):] + "?width=600"
}

func (g *game) entity() core.Entity {
	title := g.label
	if title == "" {
		title = g.labelMul
	}
	e := core.Entity{Kind: core.KindGame, Title: title, IDs: map[string]string{"wikidata": g.qid}, Extra: map[string]string{}}
	if g.date != "" {
		e.Year, _ = strconv.Atoi(g.date[:4])
		if g.prec >= 11 {
			e.Extra["release_date"] = g.date
		}
	}
	if len(g.platforms) > 0 {
		e.Extra["platforms"] = strings.Join(g.platforms, ",")
		if len(g.platforms) == 1 {
			e.Extra["platform"] = g.platforms[0]
		}
	}
	put := func(k string, vs []string) {
		if len(vs) > 0 {
			e.Extra[k] = strings.Join(vs, ", ")
		}
	}
	put("developer", g.developers)
	put("publisher", g.publishers)
	put("genres", g.gs)
	var alts []string
	for _, a := range g.aliases {
		if a != title && len(alts) < 10 {
			alts = append(alts, a)
		}
	}
	if len(alts) > 0 {
		e.Extra["alt_titles"] = strings.Join(alts, "|")
	}
	if g.steam != "" {
		e.IDs["steam"] = g.steam
	}
	if g.igdb != "" {
		e.IDs["igdb"] = g.igdb
	}
	if g.image != "" {
		e.ImageRefs = map[string]string{"poster": g.image}
	}
	return e
}

func (g *game) on(slug string) bool {
	for _, p := range g.platforms {
		if p == slug {
			return true
		}
	}
	return false
}

type searchResult struct {
	Search []struct {
		ID string `json:"id"`
	} `json:"search"`
	Error *struct {
		Info string `json:"info"`
	} `json:"error"`
}

// Lookup finds games by name with wbsearchentities, then keeps the video games among the
// candidates with one SPARQL query, in the search order.
func (c *GameClient) Lookup(ctx context.Context, q core.Query) ([]core.Entity, error) {
	if q.Kind != core.KindGame {
		return nil, nil
	}
	if id := strings.TrimPrefix(q.IDs["wikidata"], "wikidata:"); qidRE.MatchString(id) {
		e, err := c.Get(ctx, core.KindGame, id)
		if err != nil {
			if errors.Is(err, core.ErrNotFound) {
				return nil, nil
			}
			return nil, err
		}
		return []core.Entity{*e}, nil
	}
	text := strings.TrimSpace(q.Text)
	if text == "" {
		return nil, nil
	}
	v := url.Values{"action": {"wbsearchentities"}, "search": {text}, "language": {"en"}, "type": {"item"},
		"limit": {"20"}, "format": {"json"}}
	var sr searchResult
	if err := c.G.Get(ctx, c.APIURL+"?"+v.Encode(), 24*time.Hour, &sr); err != nil {
		return nil, err
	}
	if sr.Error != nil {
		return nil, fmt.Errorf("%s: %s", GamesInfo.Name, sr.Error.Info)
	}
	var qids []string
	for _, r := range sr.Search {
		if qidRE.MatchString(r.ID) {
			qids = addUnique(qids, r.ID)
		}
	}
	if len(qids) == 0 {
		return nil, nil
	}
	games, err := c.details(ctx, qids, 24*time.Hour)
	if err != nil {
		if errors.Is(err, core.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var out []core.Entity
	for _, id := range qids {
		g := games[id]
		if g == nil {
			continue
		}
		if q.Platform != "" && !g.on(q.Platform) {
			continue
		}
		e := g.entity()
		if e.Title == "" {
			continue
		}
		if q.Year > 0 && e.Year > 0 && (e.Year < q.Year-1 || e.Year > q.Year+1) {
			continue
		}
		if q.Platform != "" {
			e.Extra["platform"] = q.Platform
		}
		out = append(out, e)
	}
	return out, nil
}

// Get returns the game with a QID ("Q12345").
func (c *GameClient) Get(ctx context.Context, _ core.MediaKind, id string) (*core.Entity, error) {
	id = strings.TrimPrefix(strings.TrimSpace(id), "wikidata:")
	if !qidRE.MatchString(id) {
		return nil, fmt.Errorf("%s: bad id %q: %w", GamesInfo.Name, id, core.ErrNotFound)
	}
	games, err := c.details(ctx, []string{id}, 7*24*time.Hour)
	if err != nil {
		return nil, err
	}
	g := games[id]
	if g == nil {
		return nil, fmt.Errorf("%s: %s: %w", GamesInfo.Name, id, core.ErrNotFound)
	}
	e := g.entity()
	return &e, nil
}
