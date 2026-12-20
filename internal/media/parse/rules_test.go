package parse

import (
	"github.com/macklus/arrgo/internal/core"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinRulesAreValidAndParseTheirExamples(t *testing.T) {
	names := map[string]bool{}
	for _, r := range Builtin() {
		if names[r.Name] {
			t.Errorf("duplicate rule name %s", r.Name)
		}
		names[r.Name] = true
		if r.Example == "" && r.Engine == EngineArrgo { // Sonarr/Radarr rules are tested in internal/media/parse/arr
			t.Errorf("%s: builtin rules need an example", r.Name)
		}
		if err := CheckRule(r); err != nil {
			t.Errorf("%s: %v", r.Name, err)
		}
	}
}

func TestTVNames(t *testing.T) {
	cases := []struct {
		in       string
		title    string
		year     int
		season   int
		episodes []int
		full     bool
		absolute int
		air      string
		rule     string
	}{
		// Telegram uploads
		{in: "Bola de Dan - 01", title: "Bola de Dan", absolute: 1, rule: "anime-bare"},
		{in: "34x12 Los Simpson @La_Comunidad", title: "Los Simpson", season: 34, episodes: []int{12}, rule: "nxnn-leading"},
		{in: "Magi Sinbad no Bouken 12", title: "Magi Sinbad no Bouken", absolute: 12, rule: "title-number"},
		{in: "Magi Sinbad no Bouken 12 [1080p].mkv", title: "Magi Sinbad no Bouken", absolute: 12, rule: "title-number"},
		// Scene / P2P
		{in: "Show.Name.S01E02.1080p.WEB-DL.x264-GRP.mkv", title: "Show Name", season: 1, episodes: []int{2}, rule: "sxxeyy"},
		{in: "Show Name - S01E02 - Episode Title [WEBDL-1080p].mkv", title: "Show Name", season: 1, episodes: []int{2}, rule: "sxxeyy"},
		{in: "show.name.s1e2.hdtv.mkv", title: "show name", season: 1, episodes: []int{2}, rule: "sxxeyy"},
		{in: "Show.Name.S01.E02.720p", title: "Show Name", season: 1, episodes: []int{2}, rule: "sxxeyy"},
		{in: "Show.Name.S01E01-E03.720p", title: "Show Name", season: 1, episodes: []int{1, 2, 3}, rule: "sxxeyy"},
		{in: "Show.Name.S01E01E02.720p", title: "Show Name", season: 1, episodes: []int{1, 2}, rule: "sxxeyy"},
		{in: "Show.Name.(2019).S02E05.1080p", title: "Show Name", year: 2019, season: 2, episodes: []int{5}, rule: "sxxeyy"},
		{in: "Show Name S01 Ep02 1080p", title: "Show Name", season: 1, episodes: []int{2}, rule: "sxx-episode-word"},
		{in: "Show Name 1x02 Title.avi", title: "Show Name", season: 1, episodes: []int{2}, rule: "nxnn"},
		{in: "Show Name 1x02-1x03.avi", title: "Show Name", season: 1, episodes: []int{2, 3}, rule: "nxnn"},
		{in: "Show.Name.102.HDTV.XviD-GRP", title: "Show Name", season: 1, episodes: []int{2}, rule: "code-before-tags"},
		// Word forms, several languages
		{in: "Show Name Season 1 Episode 2.mkv", title: "Show Name", season: 1, episodes: []int{2}, rule: "season-episode-words"},
		{in: "Serie - Temporada 1 Capitulo 3 [HDTV 720p].mkv", title: "Serie", season: 1, episodes: []int{3}, rule: "season-episode-words"},
		{in: "Serie T02E05 720p.mkv", title: "Serie", season: 2, episodes: []int{5}, rule: "season-episode-words"},
		{in: "Serie Temporada 2 Capitulos 1 al 3", title: "Serie", season: 2, episodes: []int{1, 2, 3}, rule: "season-episode-words"},
		{in: "Serie Staffel 3 Folge 4 German.mkv", title: "Serie", season: 3, episodes: []int{4}, rule: "season-episode-words"},
		{in: "Serie Saison 1 Episode 7 VOSTFR.mkv", title: "Serie", season: 1, episodes: []int{7}, rule: "season-episode-words"},
		// Spanish trackers
		{in: "Serie [HDTV 720p][Cap.101][AC3 5.1 Castellano]", title: "Serie", season: 1, episodes: []int{1}, rule: "cap-code"},
		{in: "Serie [HDTV][Cap.1012][Castellano]", title: "Serie", season: 10, episodes: []int{12}, rule: "cap-code"},
		{in: "Serie [HDTV 720p][Cap.101_103][AC3 5.1 Castellano]", title: "Serie", season: 1, episodes: []int{1, 2, 3}, rule: "cap-code"},
		{in: "[ www.Torrenting.com ] - Serie.S01E01.720p.mkv", title: "Serie", season: 1, episodes: []int{1}, rule: "sxxeyy"},
		{in: "www.site.org - Serie 2x05 720p.mkv", title: "Serie", season: 2, episodes: []int{5}, rule: "nxnn"},
		// Daily
		{in: "The.Daily.Show.2024.01.15.720p.WEB.h264-GRP", title: "The Daily Show", air: "2024-01-15", rule: "daily-ymd"},
		{in: "The Daily Show 15-01-2024 720p", title: "The Daily Show", air: "2024-01-15", rule: "daily-dmy"},
		// Mini-series
		{in: "Planet.Earth.2of11.1080p.BluRay.x264-GRP", title: "Planet Earth", season: 1, episodes: []int{2}, rule: "part-of"},
		{in: "Documentary Part 3 of 6 720p", title: "Documentary", season: 1, episodes: []int{3}, rule: "part-of"},
		// Season packs
		{in: "Show.Name.S02.1080p.WEB-DL.x264-GRP", title: "Show Name", season: 2, full: true, rule: "season-pack"},
		{in: "Show Name Season 2 Complete 720p", title: "Show Name", season: 2, full: true, rule: "season-words"},
		{in: "Serie Temporada 3 Completa [HDTV]", title: "Serie", season: 3, full: true, rule: "season-words"},
		{in: "Show.Name.S01-S03.1080p.BluRay.x264-GRP", title: "Show Name", season: 1, full: true, rule: "season-range"},
		// Anime
		{in: "[SubsPlease] One Piece - 1093 (1080p) [ABCD1234].mkv", title: "One Piece", absolute: 1093, rule: "anime-absolute"},
		{in: "[Erai-raws] Show Name - 05v2 [720p].mkv", title: "Show Name", absolute: 5, rule: "anime-absolute"},
		{in: "[SubsPlease] Oshi no Ko S2 - 05 (1080p) [ABCD1234].mkv", title: "Oshi no Ko", season: 2, episodes: []int{5}, rule: "anime-season"},
		{in: "[Group] Show - S01E05 [1080p].mkv", title: "Show", season: 1, episodes: []int{5}, rule: "sxxeyy"},
		{in: "Show Name - 05 (1080p).mkv", title: "Show Name", absolute: 5, rule: "anime-bare"},
		// Episode only
		{in: "Show Name - Episode 5 [720p].mkv", title: "Show Name", season: 1, episodes: []int{5}, rule: "episode-word"},
		{in: "Show_Name_Ep_12.mp4", title: "Show Name", season: 1, episodes: []int{12}, rule: "episode-word"},
	}
	for _, c := range cases {
		// arrgo's own rules, with the rule that must match; then the full parser (Sonarr
		// port first) must read the same data, whichever rule matches.
		for _, run := range []struct {
			name  string
			parse func(string, bool) (core.Parsed, tvInfo, bool)
		}{{"arrgo rules", Rules().parseTVArrgo}, {"full parser", Rules().parseTV}} {
			p, info, ok := run.parse(c.in, false)
			if !ok {
				t.Errorf("%s (%s): not parsed", c.in, run.name)
				continue
			}
			// Sonarr reads "Show - Episode 5" (no season) as absolute 5; the library matches it
			// to S01E05 when the series has no absolute numbers.
			absAsEp := run.name == "full parser" && c.season == 1 && len(c.episodes) == 1 && p.Season == 0 && p.Absolute == c.episodes[0]
			if !absAsEp && (p.Title != c.title || p.Year != c.year || p.Season != c.season || !slices.Equal(p.Episodes, c.episodes) ||
				p.FullSeason != c.full || p.Absolute != c.absolute || p.AirDate != c.air) || run.name == "arrgo rules" && info.rule != c.rule {
				t.Errorf("%s (%s):\n got %q %d S%d %v full=%v abs=%d air=%q rule=%s\nwant %q %d S%d %v full=%v abs=%d air=%q rule=%s", c.in, run.name,
					p.Title, p.Year, p.Season, p.Episodes, p.FullSeason, p.Absolute, p.AirDate, info.rule,
					c.title, c.year, c.season, c.episodes, c.full, c.absolute, c.air, c.rule)
			}
		}
	}
}

func TestNotTV(t *testing.T) {
	for _, in := range []string{
		"Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.Atmos.H.264-FLUX",
		"Harry.Potter.and.the.Deathly.Hallows.Part.1.2010.1080p.BluRay.x264-GRP",
		"Blade.Runner.2049.2017.1080p.BluRay.x264-GRP",
		"Prince - 1999 (1982) [FLAC]",
		"Movie 1920x1080 2020",
		"The Daily Show 2024 13 45",
	} {
		if p, info, ok := Rules().parseTV(in, false); ok {
			t.Errorf("%s: parsed as TV by %s: %+v", in, info.rule, p)
		}
	}
}

func TestMovieNames(t *testing.T) {
	cases := []struct {
		in, title string
		year      int
	}{
		{"Dune (2021) [2160p] [BluRay] [x265]", "Dune", 2021},
		{"Dune.Part.Two.2024.1080p.WEB-DL.DDP5.1.Atmos.H.264-FLUX", "Dune Part Two", 2024},
		{"Aliens.Special.Edition.1986.1080p.BluRay.x264-GRP", "Aliens", 1986},
		{"Blade Runner Director's Cut (1982) 1080p", "Blade Runner", 1982},
		{"[ www.Torrenting.com ] - Arrival.2016.1080p.mkv", "Arrival", 2016},
		{"Dune Parte Dos [BluRay 1080p][Castellano][www.example.com].mkv", "Dune Parte Dos", 0},
		{"Dune [4K][2021].mkv", "Dune", 2021},
		{"Amelie.AKA.Le.Fabuleux.Destin.2001.1080p", "Amelie", 2001},
		{"Leon.The.Professional.1994.EXTENDED.1080p.BluRay", "Leon The Professional", 1994},
	}
	for _, c := range cases {
		p, ok := Movie(c.in)
		if !ok || p.Title != c.title || p.Year != c.year {
			t.Errorf("%s: got %q %d %v, want %q %d", c.in, p.Title, p.Year, ok, c.title, c.year)
		}
	}
}

func TestTVPath(t *testing.T) {
	cases := []struct {
		in       string
		title    string
		year     int
		season   int
		episodes []int
	}{
		{"/data/downloads/torrent/Show.Name.S02.1080p.WEB/E05.mkv", "Show Name", 0, 2, []int{5}},
		{"/data/downloads/torrent/Show.Name.S02.1080p.WEB/Show.Name.S02E05.1080p.mkv", "Show Name", 0, 2, []int{5}},
		{"Show Name (2019)/Season 3/05 - The Title.mkv", "Show Name", 2019, 3, []int{5}},
		{"/downloads/Serie Temporada 2/Capitulo 7.avi", "Serie", 0, 2, []int{7}},
		{"/downloads/Serie/Temporada 1/Serie 1x04.mkv", "Serie", 0, 1, []int{4}},
		{"/downloads/Mini Series/Episode 3.mkv", "Mini Series", 0, 1, []int{3}},
	}
	for _, c := range cases {
		p, ok := TVPath(c.in)
		if !ok || p.Title != c.title || p.Year != c.year || p.Season != c.season || !slices.Equal(p.Episodes, c.episodes) {
			t.Errorf("%s: got %q %d S%d %v %v", c.in, p.Title, p.Year, p.Season, p.Episodes, ok)
		}
	}
	if p, ok := TVPath("E05.mkv"); !ok || p.Title != "" || p.Episode != 5 {
		t.Errorf("a bare episode file: %+v %v", p, ok)
	}
	if _, ok := TVPath("/downloads/Some Folder/random.mkv"); ok {
		t.Error("a file without episode marks is not an episode")
	}
}

func TestUserRules(t *testing.T) {
	defer Use(Rules(), 0)
	before := CurrentVersion()
	custom := Rule{Kind: RuleTV, Name: "chapter-dot", Priority: 5, Enabled: true,
		Pattern: `\bChap (?P<season>\d+) (?P<episode>\d+)\b`, Example: "My Show Chap.2.14"}
	if err := CheckRule(custom); err != nil {
		t.Fatal(err)
	}
	rs, errs := Compile(append(Builtin(), custom))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	Use(rs, 1)
	if CurrentVersion() <= before {
		t.Fatal("a new generation must raise the parse version")
	}
	p, ok := TV("My.Show.Chap.2.14.720p")
	if !ok || p.Title != "My Show" || p.Season != 2 || !slices.Equal(p.Episodes, []int{14}) {
		t.Fatalf("custom rule: %+v %v", p, ok)
	}
	for _, bad := range []Rule{
		{Kind: RuleTV, Name: "x", Pattern: `(`},
		{Kind: RuleTV, Name: "x", Pattern: `(?P<title>.+)`},
		{Kind: RuleTV, Name: "x", Pattern: `(?P<colour>\d)`},
		{Kind: RuleMovie, Name: "x", Pattern: `(?P<year>\d{4})`, Example: "nothing here"},
		{Kind: "music", Name: "x", Pattern: `a`},
	} {
		if err := CheckRule(bad); err == nil {
			t.Errorf("%s accepted", bad.Pattern)
		} else if strings.TrimSpace(err.Error()) == "" {
			t.Error("empty error")
		}
	}
	// A disabled rule does nothing and changes the hash.
	custom.Enabled = false
	rs2, _ := Compile(append(Builtin(), custom))
	if rs2.Hash() == rs.Hash() {
		t.Fatal("hash must change")
	}
}
