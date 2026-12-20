// Tests ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo.
//
//	Sonarr src/NzbDrone.Core.Test/ParserTests/ReleaseGroupParserFixture.cs (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core.Test/ParserTests/ReleaseGroupParserFixture.cs (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// The case data lives in fixtures_test.go (generated from the [TestCase] attributes).
// Every upstream test calls ParseReleaseGroup and compares it with the expected group
// (or null, which is "" here). Not ported: Sonarr's [Test]
// should_not_include_extension_in_release_group, which goes through Parser.ParsePath
// (the tv package); Radarr has the same title as a [TestCase] on ParseReleaseGroup, and
// TestRemoveFileExtension below checks the extension handling directly.
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package group

import "testing"

type fixtureCase struct {
	method string
	args   []any
}

func runFixture(t *testing.T, app string, parse func(string) string, cases []fixtureCase) {
	for i, c := range cases {
		title, _ := c.args[0].(string)
		want := ""
		if len(c.args) > 1 {
			want, _ = c.args[1].(string) // nil (C# null) stays ""
		}
		if got := parse(title); got != want {
			t.Errorf("%s #%d %s(%q) = %q, want %q", app, i, c.method, title, got, want)
		}
	}
}

func TestSonarrReleaseGroupParserFixture(t *testing.T) {
	runFixture(t, "Sonarr", ParseTV, sonarrCases)
}

func TestRadarrReleaseGroupParserFixture(t *testing.T) {
	runFixture(t, "Radarr", ParseMovie, radarrCases)
}

func TestRemoveFileExtension(t *testing.T) {
	tests := []struct {
		in    string
		movie bool
		want  string
	}{
		{"Series.S01E01.x264-archivist.mkv", false, "Series.S01E01.x264-archivist"},
		{"Movie.2020.x264-GRP.nzb", false, "Movie.2020.x264-GRP"},
		{"Movie.2020.x264-GRP.mk3d", false, "Movie.2020.x264-GRP.mk3d"},
		{"Movie.2020.x264-GRP.mk3d", true, "Movie.2020.x264-GRP"},
		{"Movie.2020.x264-GRP.DTS", true, "Movie.2020.x264-GRP.DTS"},
	}
	for _, tt := range tests {
		if got := removeFileExtension(tt.in, tt.movie); got != tt.want {
			t.Errorf("removeFileExtension(%q, %v) = %q, want %q", tt.in, tt.movie, got, tt.want)
		}
	}
}
