// Package libretro downloads and parses the game DATs of the libretro-database repository
// (No-Intro for cartridges, Redump for discs, libretro's own DATs for computers and arcade, and
// the "metadat" files that add release year, developer, publisher and genre) and turns them
// into game entities, one per title and platform, with the ROM hashes of every kept variant.
// It keeps no cache: the files are large and the caller re-downloads them on its own schedule.
package libretro

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
)

// DefaultURL is the raw file base of libretro-database.
const DefaultURL = "https://raw.githubusercontent.com/libretro/libretro-database/master"

// ErrUnknownPlatform is returned by Fetch for a slug without DATs in Systems.
var ErrUnknownPlatform = errors.New("libretro: no DATs for this platform")

// errNotFound marks a DAT the server does not have (renamed or removed upstream).
var errNotFound = errors.New("not found")

// Client downloads DATs from libretro-database (or a mirror with the same layout).
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a client for base ("" = DefaultURL).
func New(base string) *Client {
	if base == "" {
		base = DefaultURL
	}
	return &Client{BaseURL: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 10 * time.Minute}}
}

// Game is one title on one platform with the ROMs of all its kept variants.
type Game struct {
	Platform string
	ID       string // "<slug>:<key>", e.g. "snes:super-mario-world"
	Entity   core.Entity
	ROMs     []ROM
}

// open downloads path (relative to BaseURL).
func (c *Client) open(ctx context.Context, path string) (io.ReadCloser, error) {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	u := strings.TrimRight(c.BaseURL, "/") + "/" + strings.Join(parts, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", catalog.UserAgent)
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return nil, fmt.Errorf("libretro: %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("libretro: %s: %w", path, errNotFound)
		}
		return nil, fmt.Errorf("libretro: %s: HTTP %d", path, resp.StatusCode)
	}
	return resp.Body, nil
}

// parseFile downloads and stream-parses one DAT.
func (c *Client) parseFile(ctx context.Context, path string, fn func(DATGame) error) error {
	body, err := c.open(ctx, path)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := ParseDATFunc(body, fn); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// details are the values metadat files add to an entry.
type details struct {
	year, developer, publisher, genre, overview string
}

func (d *details) fill(o details) {
	set(&d.year, o.year)
	set(&d.developer, o.developer)
	set(&d.publisher, o.publisher)
	set(&d.genre, o.genre)
	set(&d.overview, o.overview)
}

// metaIndex finds details by ROM crc, serial or name.
type metaIndex map[string]*details

func normSerial(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func gameDetails(g DATGame) details {
	d := details{year: g.ReleaseYear, developer: g.Developer, publisher: g.Publisher, genre: g.Genre}
	// No-Intro DATs repeat the name as description; the rich libretro DATs put a synopsis there.
	if g.Description != "" && g.Description != g.Name && g.Description != g.Comment {
		d.overview = g.Description
	}
	return d
}

func (m metaIndex) add(g DATGame) {
	d := gameDetails(g)
	if d == (details{}) {
		return
	}
	put := func(key string) {
		if e, ok := m[key]; ok {
			e.fill(d)
			return
		}
		cp := d
		m[key] = &cp
	}
	for _, r := range g.ROMs {
		if r.CRC != "" {
			put("crc:" + r.CRC)
		}
		if s := normSerial(r.Serial); s != "" {
			put("serial:" + s)
		}
	}
	if s := normSerial(g.Serial); s != "" {
		put("serial:" + s)
	}
	for _, n := range []string{g.Name, g.Comment} {
		if n != "" {
			put("name:" + strings.ToLower(n))
		}
	}
}

// lookup returns the details of an entry: by crc first, then serial, then name.
func (m metaIndex) lookup(g DATGame) details {
	var d details
	for _, r := range g.ROMs {
		if e, ok := m["crc:"+r.CRC]; ok && r.CRC != "" {
			d.fill(*e)
		}
	}
	serials := []string{g.Serial}
	for _, r := range g.ROMs {
		serials = append(serials, r.Serial)
	}
	for _, s := range serials {
		if s = normSerial(s); s != "" {
			if e, ok := m["serial:"+s]; ok {
				d.fill(*e)
			}
		}
	}
	if e, ok := m["name:"+strings.ToLower(g.Name)]; ok && g.Name != "" {
		d.fill(*e)
	}
	return d
}

// variant is one DAT entry of a title.
type variant struct {
	name, title string
	regions     []string
	serial      string
	det         details
	unwanted    bool
	roms        []ROM
}

// rank orders variants: retail first, then World, USA, Europe, other regions, Japan.
func (v *variant) rank() int {
	r := 3
	if len(v.regions) > 0 {
		switch v.regions[0] {
		case "World":
			r = 0
		case "USA":
			r = 1
		case "Europe":
			r = 2
		case "Japan":
			r = 4
		}
	}
	if v.unwanted {
		r += 100
	}
	return r
}

// Fetch downloads the DATs and metadat files of a platform and returns its games sorted by
// ID. Regional and revision variants of a title are grouped into one Game. BIOS entries are
// dropped; demos, betas, prototypes, samples, programs, pirates, bootlegs and hacks are kept
// only when a title has nothing else. A DAT missing upstream (HTTP 404) is skipped as long as
// one main DAT of the platform downloads.
func (c *Client) Fetch(ctx context.Context, slug string) ([]Game, error) {
	files, ok := Systems[slug]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownPlatform, slug)
	}
	idx := metaIndex{}
	for _, f := range Meta[slug] {
		err := c.parseFile(ctx, f, func(g DATGame) error { idx.add(g); return nil })
		if err != nil && !errors.Is(err, errNotFound) {
			return nil, err
		}
	}

	groups := map[string][]*variant{}
	loaded := 0
	var missing []string
	for _, f := range files {
		err := c.parseFile(ctx, f, func(g DATGame) error {
			if g.Name == "" || isBIOS(g.Name) {
				return nil
			}
			v := &variant{name: g.Name, title: BaseTitle(g.Name), regions: regions(g.Region, g.Name),
				serial: g.Serial, unwanted: isUnwanted(g.Name)}
			v.det = gameDetails(g)
			v.det.fill(idx.lookup(g))
			for _, r := range g.ROMs {
				if r.Serial == "" {
					r.Serial = g.Serial
				}
				if r.CRC == "" && r.MD5 == "" && r.SHA1 == "" && r.Serial == "" {
					continue // nothing to verify a file with
				}
				v.roms = append(v.roms, r)
			}
			key := slugKey(primaryTitle(v.title))
			groups[key] = append(groups[key], v)
			return nil
		})
		switch {
		case err == nil:
			loaded++
		case errors.Is(err, errNotFound):
			missing = append(missing, f)
		default:
			return nil, err
		}
	}
	if loaded == 0 {
		return nil, fmt.Errorf("libretro: %s: no DAT could be downloaded (%s)", slug, strings.Join(missing, ", "))
	}

	out := make([]Game, 0, len(groups))
	for key, vs := range groups {
		out = append(out, buildGame(slug, key, vs))
	}
	slices.SortFunc(out, func(a, b Game) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// primaryTitle returns the first of the titles of "Aero Fighters 2 / Sonic Wings 2".
func primaryTitle(t string) string {
	if i := strings.Index(t, " / "); i > 0 {
		return strings.TrimSpace(t[:i])
	}
	return t
}

func buildGame(slug, key string, vs []*variant) Game {
	kept := vs[:0:0]
	for _, v := range vs {
		if !v.unwanted {
			kept = append(kept, v)
		}
	}
	if len(kept) == 0 {
		kept = vs
	}
	slices.SortStableFunc(kept, func(a, b *variant) int {
		if c := cmp.Compare(a.rank(), b.rank()); c != 0 {
			return c
		}
		return cmp.Compare(a.name, b.name)
	})

	id := slug + ":" + key
	title := primaryTitle(kept[0].title)
	normTitle := textnorm.Title(title)
	var (
		det                   details
		year                  int
		regs, alts, serials   []string
		seenReg, seenAlt, seS = map[string]bool{}, map[string]bool{normTitle: true}, map[string]bool{}
		roms                  []ROM
		seenROM               = map[ROM]bool{} // without serial: Redump repeats discs per serial
	)
	for _, v := range kept {
		det.fill(v.det)
		if y := parseYear(v.det.year); y > 0 && (year == 0 || y < year) {
			year = y
		}
		for _, r := range v.regions {
			if !seenReg[r] {
				seenReg[r] = true
				regs = append(regs, r)
			}
		}
		for _, t := range strings.Split(v.title, " / ") {
			t = strings.TrimSpace(t)
			if n := textnorm.Title(t); n != "" && !seenAlt[n] {
				seenAlt[n] = true
				alts = append(alts, t)
			}
		}
		if v.serial != "" && !seS[v.serial] {
			seS[v.serial] = true
			serials = append(serials, v.serial)
		}
		for _, r := range v.roms {
			k := r
			k.Serial = ""
			if !seenROM[k] {
				seenROM[k] = true
				roms = append(roms, r)
			}
		}
	}

	extra := map[string]string{"platform": slug, "platforms": slug}
	put := func(k, v string) {
		if v != "" {
			extra[k] = v
		}
	}
	put("regions", strings.Join(regs, ", "))
	put("alt_titles", strings.Join(alts, "|"))
	put("developer", det.developer)
	put("publisher", det.publisher)
	put("genres", genres(det.genre))
	put("serial", strings.Join(serials, ", "))

	return Game{
		Platform: slug,
		ID:       id,
		ROMs:     roms,
		Entity: core.Entity{
			Kind:     core.KindGame,
			Title:    title,
			Year:     year,
			Overview: det.overview,
			IDs:      map[string]string{"libretro": id},
			Extra:    extra,
		},
	}
}

// parseYear reads the year of "1991", "1991-11-21" or 1991 (0 when unknown, e.g. "199x").
func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1950 || y > 2100 {
		return 0
	}
	return y
}

// genres turns "Action / Shooter" or "Action, Shooter" into "Action, Shooter".
func genres(s string) string {
	var out []string
	seen := map[string]bool{}
	for _, g := range strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == ',' || r == ';' }) {
		if g = strings.TrimSpace(g); g != "" && !seen[strings.ToLower(g)] {
			seen[strings.ToLower(g)] = true
			out = append(out, g)
		}
	}
	return strings.Join(out, ", ")
}
