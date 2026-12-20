// Ported from Sonarr and Radarr (GPL-3.0):
//
//	Sonarr a9236f8c8240f11fdc55a66b359a277e34677c4e
//	Radarr 9deb1d9d5e6db63a3e072b16a21a49554516e47e
//	  src/NzbDrone.Core.Test/ParserTests/QualityParserFixture.cs
//	  src/NzbDrone.Core.Test/ParserTests/ExtendedQualityParserRegex.cs
//
// The [TestCase] data lives in sonarr_cases_test.go and radarr_cases_test.go
// (generated); the assertions of each upstream test method are below. No upstream
// case is skipped.

package quality

import (
	"strings"
	"testing"
)

// upstreamCase is one NUnit [TestCase]: the test method, the title and the remaining
// bool/int arguments (HasBool/HasInt tell whether they were given).
type upstreamCase struct {
	Method  string
	Title   string
	Bool    bool
	Int     int
	HasBool bool
	HasInt  bool
}

var sonarrQualityMethods = map[string]Quality{
	"should_parse_sdtv_quality":              SonarrSDTV,
	"should_parse_dvd_quality":               SonarrDVD,
	"should_parse_webdl480p_quality":         SonarrWEBDL480p,
	"should_parse_bluray480p_quality":        SonarrBluray480p,
	"should_parse_webrip480p_quality":        SonarrWEBRip480p,
	"should_parse_bluray576p_quality":        SonarrBluray576p,
	"should_parse_hdtv720p_quality":          SonarrHDTV720p,
	"should_parse_hdtv1080p_quality":         SonarrHDTV1080p,
	"should_parse_hdtv2160p_quality":         SonarrHDTV2160p,
	"should_parse_webdl720p_quality":         SonarrWEBDL720p,
	"should_parse_webrip720p_quality":        SonarrWEBRip720p,
	"should_parse_webdl1080p_quality":        SonarrWEBDL1080p,
	"should_parse_webrip1080p_quality":       SonarrWEBRip1080p,
	"should_parse_webdl2160p_quality":        SonarrWEBDL2160p,
	"should_parse_webrip2160p_quality":       SonarrWEBRip2160p,
	"should_parse_bluray720p_quality":        SonarrBluray720p,
	"should_parse_bluray1080p_quality":       SonarrBluray1080p,
	"should_parse_bluray1080p_remux_quality": SonarrBluray1080pRemux,
	"should_parse_bluray2160p_quality":       SonarrBluray2160p,
	"should_parse_bluray2160p_remux_quality": SonarrBluray2160pRemux,
	"should_parse_raw_quality":               SonarrRAWHD,
	"quality_parse":                          Unknown,
}

// detectionMethods: expected (source, resolution) detection sources.
var detectionMethods = map[string][2]DetectionSource{
	"should_parse_full_quality_from_name":                         {DetectedName, DetectedName},
	"should_parse_resolution_from_name":                           {DetectedUnknown, DetectedName},
	"should_parse_source_from_name":                               {DetectedName, DetectedUnknown},
	"should_parse_quality_from_extension":                         {DetectedExtension, DetectedExtension},
	"should_parse_resolution_from_name_and_source_from_extension": {DetectedExtension, DetectedName},
}

// checkCommon asserts the methods both fixtures share; it reports whether it knew
// the method.
func checkCommon(t *testing.T, c upstreamCase, r Model) bool {
	t.Helper()
	if d, found := detectionMethods[c.Method]; found {
		if r.SourceDetectionSource != d[0] || r.ResolutionDetectionSource != d[1] {
			t.Errorf("detection = (%d, %d), want (%d, %d) [quality %s]", r.SourceDetectionSource, r.ResolutionDetectionSource, d[0], d[1], r.Quality)
		}
		return true
	}
	switch c.Method {
	case "should_be_able_to_parse_repack":
		if r.Revision.Version != c.Int || r.Revision.IsRepack != c.Bool {
			t.Errorf("revision = %+v, want version %d repack %v", r.Revision, c.Int, c.Bool)
		}
	case "should_be_able_to_parse_anime_version", "should_parse_version_from_title":
		if r.Revision.Version != c.Int {
			t.Errorf("version = %d, want %d", r.Revision.Version, c.Int)
		}
	case "should_parse_reality_from_title":
		if r.Revision.Real != c.Int {
			t.Errorf("real = %d, want %d", r.Revision.Real, c.Int)
		}
	default:
		return false
	}
	return true
}

func wantVersion(proper bool) int {
	if proper {
		return 2
	}
	return 1
}

func TestSonarrUpstreamCases(t *testing.T) {
	for _, c := range sonarrCases {
		t.Run(c.Method+"/"+c.Title, func(t *testing.T) {
			r := ParseTV(c.Title)
			if checkCommon(t, c, r) {
				return
			}
			want, found := sonarrQualityMethods[c.Method]
			if !found {
				t.Fatalf("no assertion for upstream method %s", c.Method)
			}
			if r.Quality != want {
				t.Errorf("quality = %s, want %s", r.Quality, want)
			}
			if v := wantVersion(c.Bool); r.Revision.Version != v {
				t.Errorf("version = %d, want %d", r.Revision.Version, v)
			}
		})
	}
}

// parsing_our_own_quality_enum_name (SelfQualityParserCases).
func TestSonarrOwnQualityNames(t *testing.T) {
	for _, q := range []Quality{
		SonarrSDTV, SonarrDVD, SonarrWEBDL480p, SonarrBluray480p, SonarrBluray576p,
		SonarrHDTV720p, SonarrHDTV1080p, SonarrHDTV2160p, SonarrWEBDL720p, SonarrWEBDL1080p,
		SonarrWEBDL2160p, SonarrBluray720p, SonarrBluray1080p, SonarrBluray2160p,
		SonarrBluray1080pRemux, SonarrBluray2160pRemux,
	} {
		name := "My series S01E01 [" + q.Name + "]"
		if got := ParseTV(name).Quality; got != q {
			t.Errorf("%q: quality = %s, want %s", name, got, q)
		}
	}
}

// should_parse_quality_from_other_source (OtherSourceQualityParserCases).
func TestSonarrOtherSource(t *testing.T) {
	for _, c := range []struct {
		s string
		q Quality
	}{
		{"SD TV", SonarrSDTV}, {"SD DVD", SonarrDVD}, {"480p WEB-DL", SonarrWEBDL480p},
		{"HD TV", SonarrHDTV720p}, {"1080p HD TV", SonarrHDTV1080p}, {"2160p HD TV", SonarrHDTV2160p},
		{"720p WEB-DL", SonarrWEBDL720p}, {"1080p WEB-DL", SonarrWEBDL1080p}, {"2160p WEB-DL", SonarrWEBDL2160p},
		{"720p BluRay", SonarrBluray720p}, {"1080p BluRay", SonarrBluray1080p}, {"2160p BluRay", SonarrBluray2160p},
		{"1080p Remux", SonarrBluray1080pRemux}, {"2160p Remux", SonarrBluray2160pRemux},
	} {
		for _, sep := range []string{"-", ".", " ", "_"} {
			title := "My series S01E01 " + strings.ReplaceAll(c.s, " ", sep)
			r := ParseTV(title)
			if r.Quality != c.q || r.Revision.Version != 1 {
				t.Errorf("%q: quality = %s v%d, want %s v1", title, r.Quality, r.Revision.Version, c.q)
			}
		}
	}
}

// radarrExpect is what Radarr's ParseAndVerifyQuality checks: the resolution unless
// ResolutionUnknown, the source, the modifier unless ModifierNone.
type radarrExpect struct {
	source     Source
	resolution Resolution
	modifier   Modifier
	noProper   bool // the method takes no proper argument (always version 1)
}

var radarrQualityMethods = map[string]radarrExpect{
	"should_parse_ts":                              {SourceTelesync, R720p, ModifierNone, false},
	"should_parse_cam":                             {SourceCam, ResolutionUnknown, ModifierNone, false},
	"should_parse_sdtv_quality":                    {SourceTV, R480p, ModifierNone, false},
	"should_parse_dvd_quality":                     {SourceDVD, ResolutionUnknown, ModifierNone, false},
	"should_parse_dvdr_quality":                    {SourceDVD, R480p, ModifierRemux, false},
	"should_parse_webdl480p_quality":               {SourceWebDL, R480p, ModifierNone, false},
	"should_parse_webrip480p_quality":              {SourceWebRip, R480p, ModifierNone, false},
	"should_parse_bluray480p_quality":              {SourceBluray, R480p, ModifierNone, false},
	"should_parse_hdtv720p_quality":                {SourceTV, R720p, ModifierNone, false},
	"should_parse_hdtv1080p_quality":               {SourceTV, R1080p, ModifierNone, false},
	"should_parse_hdtv2160p_quality":               {SourceTV, R2160p, ModifierNone, false},
	"should_parse_webdl720p_quality":               {SourceWebDL, R720p, ModifierNone, false},
	"should_parse_webrip720p_quality":              {SourceWebRip, R720p, ModifierNone, false},
	"should_parse_webdl1080p_quality":              {SourceWebDL, R1080p, ModifierNone, false},
	"should_parse_webrip1080p_quality":             {SourceWebRip, R1080p, ModifierNone, false},
	"should_parse_webdl2160p_quality":              {SourceWebDL, R2160p, ModifierNone, false},
	"should_parse_webrip2160p_quality":             {SourceWebRip, R2160p, ModifierNone, false},
	"should_parse_bluray720p_quality":              {SourceBluray, R720p, ModifierNone, false},
	"should_parse_bluray1080p_quality":             {SourceBluray, R1080p, ModifierNone, false},
	"should_parse_bluray2160p_quality":             {SourceBluray, R2160p, ModifierNone, false},
	"should_parse_bluray576p_quality":              {SourceBluray, R576p, ModifierNone, true},
	"should_parse_remux720p_as_bluray720p_quality": {SourceBluray, R720p, ModifierNone, true},
	"should_parse_remux1080p_quality":              {SourceBluray, R1080p, ModifierRemux, true},
	"should_parse_remux2160p_quality":              {SourceBluray, R2160p, ModifierRemux, true},
	"should_parse_brdisk_1080p_quality":            {SourceBluray, R1080p, ModifierBRDisk, true},
	"should_parse_raw_quality":                     {SourceTV, R1080p, ModifierRawHD, false},
	"quality_parse":                                {SourceUnknown, ResolutionUnknown, ModifierNone, false},
}

func checkRadarr(t *testing.T, r Model, e radarrExpect, proper bool) {
	t.Helper()
	if e.resolution != ResolutionUnknown && r.Quality.Resolution != int(e.resolution) {
		t.Errorf("resolution = %d, want %d [quality %s]", r.Quality.Resolution, e.resolution, r.Quality)
	}
	if r.Quality.Source != e.source {
		t.Errorf("source = %s, want %s [quality %s]", r.Quality.Source, e.source, r.Quality)
	}
	if e.modifier != ModifierNone && r.Quality.Modifier != e.modifier {
		t.Errorf("modifier = %q, want %q [quality %s]", r.Quality.Modifier, e.modifier, r.Quality)
	}
	if v := wantVersion(proper); r.Revision.Version != v {
		t.Errorf("version = %d, want %d", r.Revision.Version, v)
	}
}

func TestRadarrUpstreamCases(t *testing.T) {
	for _, c := range radarrCases {
		t.Run(c.Method+"/"+c.Title, func(t *testing.T) {
			r := ParseMovie(c.Title)
			if checkCommon(t, c, r) {
				return
			}
			if c.Method == "should_parse_ultrahd_from_title" {
				if r.Quality.Resolution != int(R2160p) {
					t.Errorf("resolution = %d, want 2160 [quality %s]", r.Quality.Resolution, r.Quality)
				}
				return
			}
			e, found := radarrQualityMethods[c.Method]
			if !found {
				t.Fatalf("no assertion for upstream method %s", c.Method)
			}
			checkRadarr(t, r, e, c.Bool && !e.noProper)
		})
	}
}

// should_parse_quality_from_other_source (OtherSourceQualityParserCases).
func TestRadarrOtherSource(t *testing.T) {
	for _, c := range []struct {
		s string
		e radarrExpect
	}{
		{"SD TV", radarrExpect{SourceTV, R480p, ModifierNone, false}},
		{"SD DVD", radarrExpect{SourceDVD, ResolutionUnknown, ModifierNone, false}},
		{"480p WEB-DL", radarrExpect{SourceWebDL, R480p, ModifierNone, false}},
		{"HD TV", radarrExpect{SourceTV, R720p, ModifierNone, false}},
		{"1080p HD TV", radarrExpect{SourceTV, R1080p, ModifierNone, false}},
		{"2160p HD TV", radarrExpect{SourceTV, R2160p, ModifierNone, false}},
		{"720p WEB-DL", radarrExpect{SourceWebDL, R720p, ModifierNone, false}},
		{"1080p WEB-DL", radarrExpect{SourceWebDL, R1080p, ModifierNone, false}},
		{"2160p WEB-DL", radarrExpect{SourceWebDL, R2160p, ModifierNone, false}},
		{"720p BluRay", radarrExpect{SourceBluray, R720p, ModifierNone, false}},
		{"1080p BluRay", radarrExpect{SourceBluray, R1080p, ModifierNone, false}},
		{"2160p BluRay", radarrExpect{SourceBluray, R2160p, ModifierNone, false}},
		{"1080p Remux", radarrExpect{SourceBluray, R1080p, ModifierRemux, false}},
		{"2160p Remux", radarrExpect{SourceBluray, R2160p, ModifierRemux, false}},
	} {
		for _, sep := range []string{"-", ".", " ", "_"} {
			title := "My series S01E01 " + strings.ReplaceAll(c.s, " ", sep)
			t.Run(title, func(t *testing.T) { checkRadarr(t, ParseMovie(title), c.e, false) })
		}
	}
}

func TestArrgo(t *testing.T) {
	for _, c := range []struct {
		movie bool
		title string
		want  string
	}{
		{false, "Series.S01E01.HDTV.XviD-LOL", "SDTV"},
		{false, "Series.S01E01.480p.WEB-DL.x264", "SDTV"},
		{false, "Series.S01E01.DVDRip.XviD", "DVD"},
		{false, "Series.S01E01.576p.BluRay.x264", "DVD"},
		{false, "Series.S01E01.720p.HDTV.x264-DIMENSION", "HDTV-720p"},
		{false, "Series.S01E01.720p.WEBRip.x264", "WEBRip-720p"},
		{false, "Series.S01E01.1080p.WEB-DL.DD5.1.H.264", "WEBDL-1080p"},
		{false, "Series.S01E01.1080i.HDTV.DD5.1.MPEG2-TrollHD", "HDTV-1080p"}, // Raw-HD
		{false, "Series.S01E01.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1", "Remux-1080p"},
		{false, "Series.S01E01.2160p.UHD.BluRay.Remux.HDR.HEVC", "Remux-2160p"},
		{false, "Series.S01E01.2160p.WEB-DL.DDP5.1.HEVC", "WEBDL-2160p"},
		{false, "Series S01E01 no quality here", ""},
		{true, "Movie.2019.CAM.x264", "CAM"},
		{true, "Movie.2019.720p.TELESYNC.x264", "CAM"},
		{true, "Movie.2019.HDTC.x264", "CAM"},
		{true, "Movie.2019.WORKPRINT.XviD", "CAM"},
		{true, "Movie.2019.DVDSCR.XviD", "DVD"},
		{true, "Movie.2019.R5.XviD", "DVD"},
		{true, "Movie.2019.1080p.BluRay.AVC.DTS-HD.MA.5.1-GROUP", "Remux-1080p"}, // BR-DISK
		{true, "Movie.2019.2160p.UHD.BluRay.HEVC.TrueHD-GROUP", "Remux-2160p"},   // BR-DISK
		{true, "Movie.2019.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1", "Remux-1080p"},
		{true, "Movie.2019.1080p.BluRay.x264-GROUP", "Bluray-1080p"},
		{true, "Movie.2019.2160p.WEBRip.x265", "WEBRip-2160p"},
	} {
		var r Model
		if c.movie {
			r = ParseMovie(c.title)
		} else {
			r = ParseTV(c.title)
		}
		if got := r.Arrgo(); got != c.want {
			t.Errorf("%q: Arrgo() = %q (quality %s), want %q", c.title, got, r.Quality, c.want)
		}
	}
}

func TestKnown(t *testing.T) {
	if !Known("[1080p WEB-DL]") || Known("[Some Group]") {
		t.Error("Known: wrong result")
	}
	if !KnownMovie("[CAM]") || Known("CAM") {
		t.Error("KnownMovie: wrong result")
	}
}

func TestFromExtension(t *testing.T) {
	if q := FromExtensionTV(".MKV"); q != SonarrHDTV720p {
		t.Errorf("tv .mkv = %s", q)
	}
	if q := FromExtensionMovie(".mkv"); q != RadarrWEBDL720p {
		t.Errorf("movie .mkv = %s", q)
	}
	if q := FromExtensionMovie(".nope"); q != Unknown {
		t.Errorf("movie .nope = %s", q)
	}
}
