// Ported from Sonarr and Radarr (GPL-3.0):
//
//	Sonarr a9236f8c8240f11fdc55a66b359a277e34677c4e  src/NzbDrone.Core/Parser/QualityParser.cs
//	Radarr 9deb1d9d5e6db63a3e072b16a21a49554516e47e  src/NzbDrone.Core/Parser/QualityParser.cs
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package quality

import (
	"time"

	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// The regular expressions of both QualityParser.cs files, verbatim. A pattern shared
// by Sonarr and Radarr (same text, same options) appears once; the others carry a
// sonarr/radarr prefix. All are compiled with the .NET dialect (regexp2).

// sonarrSourceExpr is SourceRegex of Sonarr (IgnoreCase | IgnorePatternWhitespace).
const sonarrSourceExpr = `\b(?:
                                                                (?<bluray>BluRay|Blu-Ray|HD-?DVD|BDMux|BD(?!$))|
                                                                (?<webdl>WEB[-_. ]DL(?:mux)?|WEBDL|AmazonHD|AmazonSD|iTunesHD|MaxdomeHD|NetflixU?HD|WebHD|HBOMaxHD|DisneyHD|[. ]WEB[. ](?:[xh][ .]?26[456]|AVC|HEVC|EAC3|DDP?[ .]?5[. ]1)|[. ](?-i:WEB)$|(?:720|1080|2160)p[-. ]WEB[-. ]|[-. ]WEB[-. ](?:720|1080|2160)p|\b\s\/\sWEB\s\/\s\b|(?:AMZN|ATVP|DP|NF)[. -]WEB[. -](?!Rip))|
                                                                (?<webrip>WebRip|Web-Rip|WEBMux)|
                                                                (?<hdtv>HDTV)|
                                                                (?<bdrip>BDRip|BDLight)|
                                                                (?<brrip>BRRip)|
                                                                (?<dvd>DVD|DVDRip|NTSC|PAL|xvidvd)|
                                                                (?<dsr>WS[-_. ]DSR|DSR)|
                                                                (?<pdtv>PDTV)|
                                                                (?<sdtv>SDTV)|
                                                                (?<tvrip>TVRip)
                                                                )(?:\b|$|[ .])`

// radarrSourceExpr is SourceRegex of Radarr (IgnoreCase | IgnorePatternWhitespace).
const radarrSourceExpr = `\b(?:
                                                            (?<bluray>M?Blu[-_. ]?Ray|HD[-_. ]?DVD|BD(?!$)|UHD2?BD|BDISO|BDMux|BD25|BD50|BR[-_. ]?DISK)|
                                                            (?<webdl>WEB[-_. ]?DL(?:mux)?|AmazonHD|AmazonSD|iTunesHD|MaxdomeHD|NetflixU?HD|WebHD|HBOMaxHD|DisneyHD|[. ]WEB[. ](?:[xh][ .]?26[456]|AVC|HEVC|DDP?5[. ]1)|[. ](?-i:WEB)$|(?:\d{3,4}0p)[-. ](?:Hybrid[-_. ]?)?WEB[-. ]|[-. ]WEB[-. ]\d{3,4}0p|\b\s\/\sWEB\s\/\s\b|(?:AMZN|NF|DP)[. -]WEB[. -](?!Rip))|
                                                            (?<webrip>WebRip|Web-Rip|WEBMux)|
                                                            (?<hdtv>HDTV)|
                                                            (?<bdrip>BDRip|BDLight|HD[-_. ]?DVDRip|UHDBDRip)|
                                                            (?<brrip>BRRip)|
                                                            (?<dvdr>\d?x?M?DVD-?[R59])|
                                                            (?<dvd>DVD(?!-R)|DVDRip|xvidvd)|
                                                            (?<dsr>WS[-_. ]DSR|DSR)|
                                                            (?<regional>R[0-9]{1}|REGIONAL)|
                                                            (?<scr>SCR|SCREENER|DVDSCR|DVDSCREENER)|
                                                            (?<ts>TS[-_. ]|TELESYNCH?|HD-TS|HDTS|PDVD|TSRip|HDTSRip)|
                                                            (?<tc>TC|TELECINE|HD-TC|HDTC)|
                                                            (?<cam>CAMRIP|(?:NEW)?CAM|HD-?CAM(?:Rip)?|HQCAM)|
                                                            (?<wp>WORKPRINT|WP)|
                                                            (?<pdtv>PDTV)|
                                                            (?<sdtv>SDTV)|
                                                            (?<tvrip>TVRip)
                                                            )(?:\b|$|[ .])`

// compileX compiles a pattern with RegexOptions.IgnoreCase | IgnorePatternWhitespace.
// arr.Pattern only carries IgnoreCase, so these are built with regexp2 directly, with
// the same match timeout as the arr package.
func compileX(expr string) *regexp2.Regexp {
	re := regexp2.MustCompile(expr, regexp2.IgnoreCase|regexp2.IgnorePatternWhitespace)
	re.MatchTimeout = 200 * time.Millisecond
	return re
}

var (
	// SourceRegex (Sonarr): RegexOptions.Compiled | RegexOptions.IgnoreCase | RegexOptions.IgnorePatternWhitespace.
	sonarrSourceRe = compileX(sonarrSourceExpr)
	// SourceRegex (Radarr): RegexOptions.Compiled | RegexOptions.IgnoreCase | RegexOptions.IgnorePatternWhitespace.
	radarrSourceRe = compileX(radarrSourceExpr)
	// RawHDRegex (Sonarr, Radarr).
	rawHDRe = arr.Pattern{Name: "Sonarr RawHDRegex", Expr: `\b(?<rawhd>RawHD|Raw[-_. ]HD)\b`, IgnoreCase: true}.MustCompile()
	// MPEG2Regex (Sonarr, Radarr).
	mpeg2Re = arr.Pattern{Name: "Sonarr MPEG2Regex", Expr: `\b(?<mpeg2>MPEG[-_. ]?2)\b`, IgnoreCase: false}.MustCompile()
	// BRDISKRegex (Radarr).
	radarrBRDISKRe = arr.Pattern{Name: "Radarr BRDISKRegex", Expr: `^(?!.*\b((?<!HD[._ -]|HD)DVD|BDRip|720p|MKV|XviD|WMV|d3g|(BD)?REMUX|^(?=.*1080p)(?=.*HEVC)|[xh][-_. ]?26[456]|German.*[DM]L|((?<=\d{4}).*German.*([DM]L)?)(?=.*\b(AVC|HEVC|VC[-_. ]?1|MVC|MPEG[-_. ]?2)\b))\b)(((?=.*\b(Blu[-_. ]?ray|BD|HD[-_. ]?DVD)\b)(?=.*\b(AVC|HEVC|VC[-_. ]?1|MVC|MPEG[-_. ]?2|BDMV|ISO)\b))|^((?=.*\b(((?=.*\b((.*_)?COMPLETE.*|Dis[ck])\b)(?=.*(Blu[-_. ]?ray|HD[-_. ]?DVD)))|3D[-_. ]?BD|BR[-_. ]?DISK|Full[-_. ]?Blu[-_. ]?ray|^((?=.*((BD|UHD)[-_. ]?(25|50|66|100|ISO)))))))).*`, IgnoreCase: true}.MustCompile()
	// ProperRegex (Sonarr, Radarr).
	properRe = arr.Pattern{Name: "Sonarr ProperRegex", Expr: `\b(?<proper>proper)\b`, IgnoreCase: true}.MustCompile()
	// RepackRegex (Sonarr, Radarr).
	repackRe = arr.Pattern{Name: "Sonarr RepackRegex", Expr: `\b(?<repack>repack\d?|rerip\d?)\b`, IgnoreCase: true}.MustCompile()
	// VersionRegex (Sonarr).
	sonarrVersionRe = arr.Pattern{Name: "Sonarr VersionRegex", Expr: `\d[-._ ]?v(?<version>\d)[-._ ]|\[v(?<version>\d)\]|repack(?<version>\d)|rerip(?<version>\d)|(?:480|576|720|1080|2160)p[._ ]v(?<version>\d)`, IgnoreCase: true}.MustCompile()
	// VersionRegex (Radarr).
	radarrVersionRe = arr.Pattern{Name: "Radarr VersionRegex", Expr: `\d[-._ ]?v(?<version>\d)[-._ ]|\[v(?<version>\d)\]|repack(?<version>\d)|rerip(?<version>\d)`, IgnoreCase: true}.MustCompile()
	// RealRegex (Sonarr, Radarr).
	realRe = arr.Pattern{Name: "Sonarr RealRegex", Expr: `\b(?<real>REAL)\b`, IgnoreCase: false}.MustCompile()
	// ResolutionRegex (Sonarr).
	sonarrResolutionRe = arr.Pattern{Name: "Sonarr ResolutionRegex", Expr: `\b(?:(?<R360p>360p)|(?<R480p>480p|480i|640x480|848x480)|(?<R540p>540p)|(?<R576p>576p)|(?<R720p>720p|1280x720|960p)|(?<R1080p>1080p|1920x1080|1440p|FHD|1080i|4kto1080p)|(?<R2160p>2160p|3840x2160|4k[-_. ](?:UHD|HEVC|BD|H26[56])|(?:UHD|HEVC|BD|H26[56])[-_. ]4k))\b`, IgnoreCase: true}.MustCompile()
	// ResolutionRegex (Radarr).
	radarrResolutionRe = arr.Pattern{Name: "Radarr ResolutionRegex", Expr: `\b(?:(?<R360p>360p)|(?<R480p>480p|480i|640x480|848x480)|(?<R540p>540p)|(?<R576p>576p)|(?<R720p>720p|1280x720|960p)|(?<R1080p>1080p|1920x1080|1440p|FHD|1080i|4kto1080p)|(?<R2160p>2160p|3840x2160|4k[-_. ](?:UHD|HEVC|BD|H\.?26[56])|(?:UHD|HEVC|BD|H\.?26[56])[-_. ]4k))\b`, IgnoreCase: true}.MustCompile()
	// AlternativeResolutionRegex (Sonarr, Radarr).
	alternativeResolutionRe = arr.Pattern{Name: "Sonarr AlternativeResolutionRegex", Expr: `\b(?<R2160p>UHD|4K)\b|(?<R2160p>\[4K\])`, IgnoreCase: true}.MustCompile()
	// CodecRegex (Sonarr).
	sonarrCodecRe = arr.Pattern{Name: "Sonarr CodecRegex", Expr: `\b(?:(?<x264>x264)|(?<h264>h264)|(?<xvidhd>XvidHD)|(?<xvid>Xvid)|(?<divx>divx))\b`, IgnoreCase: true}.MustCompile()
	// CodecRegex (Radarr).
	radarrCodecRe = arr.Pattern{Name: "Radarr CodecRegex", Expr: `\b(?:(?<x264>x264)|(?<h264>h264)|(?<xvidhd>XvidHD)|(?<xvid>X-?vid)|(?<divx>divx))\b`, IgnoreCase: true}.MustCompile()
	// OtherSourceRegex (Sonarr, Radarr).
	otherSourceRe = arr.Pattern{Name: "Sonarr OtherSourceRegex", Expr: `(?<hdtv>HD[-_. ]TV)|(?<sdtv>SD[-_. ]TV)`, IgnoreCase: true}.MustCompile()
	// AnimeBlurayRegex (Sonarr, Radarr).
	animeBlurayRe = arr.Pattern{Name: "Sonarr AnimeBlurayRegex", Expr: `bd(?:720|1080|2160)|(?<=[-_. (\[])bd(?=[-_. )\]])`, IgnoreCase: true}.MustCompile()
	// AnimeWebDlRegex (Sonarr, Radarr).
	animeWebDlRe = arr.Pattern{Name: "Sonarr AnimeWebDlRegex", Expr: `\[WEB\]|[\[\(]WEB[ .]`, IgnoreCase: true}.MustCompile()
	// HighDefPdtvRegex (Sonarr, Radarr).
	highDefPdtvRe = arr.Pattern{Name: "Sonarr HighDefPdtvRegex", Expr: `hr[-_. ]ws`, IgnoreCase: true}.MustCompile()
	// RemuxRegex (Sonarr).
	sonarrRemuxRe = arr.Pattern{Name: "Sonarr RemuxRegex", Expr: `(?:[_. ]|\d{4}p-|\bHybrid-)(?<remux>(?:(BD|UHD)[-_. ]?)?Remux)\b|(?<remux>(?:(BD|UHD)[-_. ]?)?Remux[_. ]\d{4}p)`, IgnoreCase: true}.MustCompile()
	// RemuxRegex (Radarr).
	radarrRemuxRe = arr.Pattern{Name: "Radarr RemuxRegex", Expr: `(?:[_. \[]|\d{4}p-|\bHybrid-)(?<remux>(?:(BD|UHD)[-_. ]?)?Remux)\b|(?<remux>(?:(BD|UHD)[-_. ]?)?Remux[_. ]\d{4}p)`, IgnoreCase: true}.MustCompile()
	// GermanRemuxRegex (Radarr).
	radarrGermanRemuxRe = arr.Pattern{Name: "Radarr GermanRemuxRegex", Expr: `((?<=\d{4}).*German.*([DM]L)?)(?=.*\b(AVC|HEVC|VC[_. -]?1|MVC|MPEG[_. -]?2))(?=.*Blu-?ray)`, IgnoreCase: true}.MustCompile()
)
