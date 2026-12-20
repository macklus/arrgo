// Ported from Sonarr and Radarr (GPL-3.0):
//
//	Sonarr a9236f8c8240f11fdc55a66b359a277e34677c4e  src/NzbDrone.Core/Parser/QualityParser.cs
//	Radarr 9deb1d9d5e6db63a3e072b16a21a49554516e47e  src/NzbDrone.Core/Parser/QualityParser.cs
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

package quality

import (
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// ParseTV is Sonarr's QualityParser.ParseQuality: the quality from the release name,
// falling back to the file extension.
func ParseTV(name string) Model {
	return parseQuality(name, ParseNameTV, FromExtensionTV, false)
}

// ParseMovie is Radarr's QualityParser.ParseQuality, which also knows CAM, TELESYNC,
// TELECINE, WORKPRINT, DVDSCR, REGIONAL, DVD-R, BR-DISK and Remux qualities.
func ParseMovie(name string) Model {
	return parseQuality(name, ParseNameMovie, FromExtensionMovie, true)
}

// Known reports whether Sonarr's ParseQualityName recognises a quality in name (the
// title parsers use it for CleanQualityBracketsRegex).
func Known(name string) bool { return ParseNameTV(name).Quality.Name != Unknown.Name }

// KnownMovie is Known with Radarr's ParseQualityName.
func KnownMovie(name string) bool { return ParseNameMovie(name).Quality.Name != Unknown.Name }

func parseQuality(name string, parseName func(string) Model, fromExt func(string) Quality, radarr bool) Model {
	if strings.TrimSpace(name) == "" {
		return newModel()
	}
	name = strings.TrimSpace(name)
	result := parseName(name)

	// Based on extension. On Unix the only invalid path character of .NET is NUL.
	if result.Quality.Name == Unknown.Name && !strings.ContainsRune(name, 0) {
		result.Quality = fromExt(pathExtension(name))
		result.SourceDetectionSource = DetectedExtension
		result.ResolutionDetectionSource = DetectedExtension
		if radarr {
			result.ModifierDetectionSource = DetectedExtension
		}
	}
	return result
}

// containsIgnoreCase is NzbDrone's string.ContainsIgnoreCase (needles are ASCII).
func containsIgnoreCase(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

func lastMatch(re *regexp2.Regexp, s string) *regexp2.Match {
	ms := arr.Matches(re, s)
	if len(ms) == 0 {
		return nil
	}
	return ms[len(ms)-1]
}

func ok(m *regexp2.Match, group string) bool { return arr.Ok(arr.Group(m, group)) }

func isSD(r Resolution) bool { return r == R360p || r == R480p || r == R540p || r == R576p }

// ParseNameTV is Sonarr's QualityParser.ParseQualityName (no extension fallback).
func ParseNameTV(name string) Model {
	normalizedName := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	result := parseModifiers(sonarrVersionRe, name, normalizedName)

	if arr.IsMatch(rawHDRe, normalizedName) {
		result.SourceDetectionSource = DetectedName
		result.ResolutionDetectionSource = DetectedName
		result.Quality = SonarrRAWHD
		return result
	}

	sourceMatch := lastMatch(sonarrSourceRe, normalizedName)
	resolution := parseResolution(sonarrResolutionRe, normalizedName)
	codec := arr.Match(sonarrCodecRe, normalizedName)
	remuxMatch := arr.IsMatch(sonarrRemuxRe, normalizedName)
	result.Resolution = resolution

	if resolution != ResolutionUnknown {
		result.ResolutionDetectionSource = DetectedName
	}

	if sourceMatch != nil {
		result.SourceDetectionSource = DetectedName

		switch {
		case ok(sourceMatch, "bluray"):
			switch {
			case ok(codec, "xvid") || ok(codec, "divx"):
				result.Quality = SonarrBluray480p
			case resolution == R2160p:
				result.Quality = pick(remuxMatch, SonarrBluray2160pRemux, SonarrBluray2160p)
			case resolution == R1080p:
				result.Quality = pick(remuxMatch, SonarrBluray1080pRemux, SonarrBluray1080p)
			case resolution == R576p:
				result.Quality = SonarrBluray576p
			case resolution == R360p || resolution == R480p || resolution == R540p:
				result.Quality = SonarrBluray480p
			// Treat a remux without a source as 1080p, not 720p.
			// 720p remux should fallback as 720p BluRay
			case remuxMatch && resolution != R720p:
				result.Quality = SonarrBluray1080pRemux
			default:
				result.Quality = SonarrBluray720p
			}
			return result

		case ok(sourceMatch, "webdl"):
			switch {
			case resolution == R2160p:
				result.Quality = SonarrWEBDL2160p
			case resolution == R1080p:
				result.Quality = SonarrWEBDL1080p
			case resolution == R720p:
				result.Quality = SonarrWEBDL720p
			case strings.Contains(name, "[WEBDL]"):
				result.Quality = SonarrWEBDL720p
			default:
				result.Quality = SonarrWEBDL480p
			}
			return result

		case ok(sourceMatch, "webrip"):
			switch resolution {
			case R2160p:
				result.Quality = SonarrWEBRip2160p
			case R1080p:
				result.Quality = SonarrWEBRip1080p
			case R720p:
				result.Quality = SonarrWEBRip720p
			default:
				result.Quality = SonarrWEBRip480p
			}
			return result

		case ok(sourceMatch, "hdtv"):
			switch {
			case arr.IsMatch(mpeg2Re, normalizedName):
				result.Quality = SonarrRAWHD
			case resolution == R2160p:
				result.Quality = SonarrHDTV2160p
			case resolution == R1080p:
				result.Quality = SonarrHDTV1080p
			case resolution == R720p:
				result.Quality = SonarrHDTV720p
			case strings.Contains(name, "[HDTV]"):
				result.Quality = SonarrHDTV720p
			default:
				result.Quality = SonarrSDTV
			}
			return result

		case ok(sourceMatch, "bdrip") || ok(sourceMatch, "brrip"):
			switch resolution {
			case R720p:
				result.Quality = SonarrBluray720p
			case R1080p:
				result.Quality = SonarrBluray1080p
			case R2160p:
				result.Quality = SonarrBluray2160p
			default:
				result.Quality = SonarrBluray480p
			}
			return result

		case ok(sourceMatch, "dvd"):
			result.Quality = SonarrDVD
			return result

		case ok(sourceMatch, "pdtv") || ok(sourceMatch, "sdtv") || ok(sourceMatch, "dsr") || ok(sourceMatch, "tvrip"):
			if q, done := pdtvQuality(&result, resolution, normalizedName, SonarrHDTV1080p, SonarrHDTV720p, SonarrSDTV); done {
				result.Quality = q
				return result
			}
		}
	}

	if sourceMatch == nil && remuxMatch && resolution != ResolutionUnknown {
		result.SourceDetectionSource = DetectedUnknown
		switch resolution {
		case R480p:
			result.Quality = SonarrBluray480p
			return result
		case R720p:
			result.Quality = SonarrBluray720p
			return result
		case R2160p:
			result.Quality = SonarrBluray2160pRemux
			return result
		case R1080p:
			result.Quality = SonarrBluray1080pRemux
			return result
		}
	}

	// Anime Bluray matching
	if arr.Match(animeBlurayRe, normalizedName) != nil {
		result.SourceDetectionSource = DetectedName
		switch {
		case isSD(resolution) || containsIgnoreCase(normalizedName, "480p"):
			result.ResolutionDetectionSource = DetectedName
			result.Quality = SonarrDVD
		case resolution == R1080p || containsIgnoreCase(normalizedName, "1080p"):
			result.ResolutionDetectionSource = DetectedName
			result.Quality = pick(remuxMatch, SonarrBluray1080pRemux, SonarrBluray1080p)
		case resolution == R2160p || containsIgnoreCase(normalizedName, "2160p"):
			result.ResolutionDetectionSource = DetectedName
			result.Quality = pick(remuxMatch, SonarrBluray2160pRemux, SonarrBluray2160p)
		// Treat a remux without a source as 1080p, not 720p.
		// 720p remux should fallback as 720p BluRay
		case remuxMatch && resolution != R720p:
			result.Quality = SonarrBluray1080pRemux
		default:
			result.Quality = SonarrBluray720p
		}
		return result
	}

	if arr.Match(animeWebDlRe, normalizedName) != nil {
		animeWebDL(&result, resolution, normalizedName, SonarrWEBDL480p, SonarrWEBDL1080p, SonarrWEBDL2160p, SonarrWEBDL720p)
		return result
	}

	if resolution != ResolutionUnknown {
		source := SourceUnknown
		if remuxMatch {
			result.SourceDetectionSource = DetectedName
			source = SourceBlurayRaw
		} else if q := FromExtensionTV(getPathExtension(name)); q.Name != Unknown.Name {
			result.SourceDetectionSource = DetectedExtension
			source = q.Source
		}
		find := func(res int, fallback Quality) Quality {
			if source == SourceUnknown {
				return fallback
			}
			return sonarrFind(source, res)
		}
		if q, done := byResolution(&result, resolution, find, SonarrHDTV2160p, SonarrHDTV1080p, SonarrHDTV720p, SonarrSDTV); done {
			result.Quality = q
			return result
		}
	}

	if ok(codec, "x264") {
		result.Quality = SonarrSDTV
		return result
	}

	// Sonarr checks "848x480" case-sensitively, Radarr ignoring case.
	if strings.Contains(normalizedName, "848x480") {
		res848(&result, normalizedName, SonarrDVD, SonarrBluray480p, SonarrSDTV)
		return result
	}

	if q, done := tailChecks(&result, normalizedName,
		SonarrBluray720p, SonarrHDTV720p, SonarrBluray1080p, SonarrHDTV1080p, SonarrBluray2160p,
		SonarrSDTV); done {
		result.Quality = q
	}
	return result
}

// ParseNameMovie is Radarr's QualityParser.ParseQualityName (no extension fallback).
func ParseNameMovie(name string) Model {
	normalizedName := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	result := parseModifiers(radarrVersionRe, name, normalizedName)

	sourceMatch := lastMatch(radarrSourceRe, normalizedName)
	resolution := parseResolution(radarrResolutionRe, normalizedName)
	codec := arr.Match(radarrCodecRe, normalizedName)
	remuxMatch := arr.IsMatch(radarrRemuxRe, normalizedName) || arr.IsMatch(radarrGermanRemuxRe, normalizedName)
	brDiskMatch := arr.IsMatch(radarrBRDISKRe, normalizedName)
	result.Resolution = resolution

	if arr.IsMatch(rawHDRe, normalizedName) && !brDiskMatch {
		result.SourceDetectionSource = DetectedName
		result.ResolutionDetectionSource = DetectedName
		result.Quality = RadarrRAWHD
		return result
	}

	if resolution != ResolutionUnknown {
		result.ResolutionDetectionSource = DetectedName
	}

	if sourceMatch != nil {
		result.SourceDetectionSource = DetectedName

		switch {
		case ok(sourceMatch, "bluray"):
			switch {
			case brDiskMatch:
				result.Quality = RadarrBRDISK
			case ok(codec, "xvid") || ok(codec, "divx"):
				result.Quality = RadarrBluray480p
			case resolution == R2160p:
				result.Quality = pick(remuxMatch, RadarrRemux2160p, RadarrBluray2160p)
			case resolution == R1080p:
				result.Quality = pick(remuxMatch, RadarrRemux1080p, RadarrBluray1080p)
			case resolution == R720p:
				result.Quality = RadarrBluray720p
			case resolution == R576p:
				result.Quality = RadarrBluray576p
			case resolution == R360p || resolution == R480p || resolution == R540p:
				result.Quality = RadarrBluray480p
			// Treat a remux without a source as 1080p, not 720p.
			// 720p remux should fallback as 720p BluRay
			case remuxMatch && resolution != R720p:
				result.Quality = RadarrRemux1080p
			default:
				result.Quality = RadarrBluray720p
			}
			return result

		case ok(sourceMatch, "webdl"):
			switch {
			case resolution == R2160p:
				result.Quality = RadarrWEBDL2160p
			case resolution == R1080p:
				result.Quality = RadarrWEBDL1080p
			case resolution == R720p:
				result.Quality = RadarrWEBDL720p
			case strings.Contains(name, "[WEBDL]"):
				result.Quality = RadarrWEBDL720p
			default:
				result.Quality = RadarrWEBDL480p
			}
			return result

		case ok(sourceMatch, "webrip"):
			switch resolution {
			case R2160p:
				result.Quality = RadarrWEBRip2160p
			case R1080p:
				result.Quality = RadarrWEBRip1080p
			case R720p:
				result.Quality = RadarrWEBRip720p
			default:
				result.Quality = RadarrWEBRip480p
			}
			return result

		case ok(sourceMatch, "scr"):
			result.Quality = RadarrDVDSCR
			return result

		case ok(sourceMatch, "cam"):
			result.Quality = RadarrCAM
			return result

		case ok(sourceMatch, "ts"):
			// Upstream sets the resolution on the (fresh) TELESYNC instance it returns.
			result.Quality = RadarrTELESYNC
			result.Quality.Resolution = int(resolution)
			return result

		case ok(sourceMatch, "tc"):
			result.Quality = RadarrTELECINE
			return result

		case ok(sourceMatch, "wp"):
			result.Quality = RadarrWORKPRINT
			return result

		case ok(sourceMatch, "regional"):
			result.Quality = RadarrREGIONAL
			return result

		case ok(sourceMatch, "hdtv"):
			switch {
			case arr.IsMatch(mpeg2Re, normalizedName):
				result.Quality = RadarrRAWHD
			case resolution == R2160p:
				result.Quality = RadarrHDTV2160p
			case resolution == R1080p:
				result.Quality = RadarrHDTV1080p
			case resolution == R720p:
				result.Quality = RadarrHDTV720p
			case strings.Contains(name, "[HDTV]"):
				result.Quality = RadarrHDTV720p
			default:
				result.Quality = RadarrSDTV
			}
			return result

		case ok(sourceMatch, "bdrip") || ok(sourceMatch, "brrip"):
			switch resolution {
			case R720p:
				result.Quality = RadarrBluray720p
			case R1080p:
				result.Quality = RadarrBluray1080p
			case R2160p:
				result.Quality = RadarrBluray2160p
			case R576p:
				result.Quality = RadarrBluray576p
			default:
				result.Quality = RadarrBluray480p
			}
			return result

		case ok(sourceMatch, "dvdr"):
			result.Quality = RadarrDVDR
			return result

		case ok(sourceMatch, "dvd"):
			result.Quality = RadarrDVD
			return result

		case ok(sourceMatch, "pdtv") || ok(sourceMatch, "sdtv") || ok(sourceMatch, "dsr") || ok(sourceMatch, "tvrip"):
			if q, done := pdtvQuality(&result, resolution, normalizedName, RadarrHDTV1080p, RadarrHDTV720p, RadarrSDTV); done {
				result.Quality = q
				return result
			}
		}
	}

	if sourceMatch == nil && remuxMatch && resolution != ResolutionUnknown {
		result.SourceDetectionSource = DetectedUnknown
		switch resolution {
		case R480p:
			result.Quality = RadarrBluray480p
			return result
		case R720p:
			result.Quality = RadarrBluray720p
			return result
		case R2160p:
			result.Quality = RadarrRemux2160p
			return result
		case R1080p:
			result.Quality = RadarrRemux1080p
			return result
		}
	}

	// Anime Bluray matching
	if arr.Match(animeBlurayRe, normalizedName) != nil {
		result.SourceDetectionSource = DetectedName
		switch {
		case isSD(resolution) || containsIgnoreCase(normalizedName, "480p"):
			result.ResolutionDetectionSource = DetectedName
			result.Quality = RadarrDVD
		case resolution == R1080p || containsIgnoreCase(normalizedName, "1080p"):
			result.ResolutionDetectionSource = DetectedName
			result.Quality = pick(remuxMatch, RadarrRemux1080p, RadarrBluray1080p)
		case resolution == R2160p || containsIgnoreCase(normalizedName, "2160p"):
			result.ResolutionDetectionSource = DetectedName
			result.Quality = pick(remuxMatch, RadarrRemux2160p, RadarrBluray2160p)
		// Treat a remux without a source as 1080p, not 720p.
		// 720p remux should fallback as 720p BluRay
		case remuxMatch && resolution != R720p:
			result.Quality = RadarrRemux1080p
		default:
			result.Quality = RadarrBluray720p
		}
		return result
	}

	if arr.Match(animeWebDlRe, normalizedName) != nil {
		animeWebDL(&result, resolution, normalizedName, RadarrWEBDL480p, RadarrWEBDL1080p, RadarrWEBDL2160p, RadarrWEBDL720p)
		return result
	}

	if resolution != ResolutionUnknown {
		source := SourceUnknown
		modifier := ModifierNone
		if remuxMatch {
			result.SourceDetectionSource = DetectedName
			source = SourceBluray
			modifier = ModifierRemux
		} else if q := FromExtensionMovie(getPathExtension(name)); q.Name != Unknown.Name {
			result.SourceDetectionSource = DetectedExtension
			source = q.Source
		}
		find := func(res int, fallback Quality) Quality {
			if source == SourceUnknown {
				return fallback
			}
			return radarrFind(source, res, modifier)
		}
		if q, done := byResolution(&result, resolution, find, RadarrHDTV2160p, RadarrHDTV1080p, RadarrHDTV720p, RadarrSDTV); done {
			result.Quality = q
			return result
		}
	}

	if ok(codec, "x264") {
		result.Quality = RadarrSDTV
		return result
	}

	if containsIgnoreCase(normalizedName, "848x480") {
		res848(&result, normalizedName, RadarrDVD, RadarrBluray480p, RadarrSDTV)
		return result
	}

	if q, done := tailChecks(&result, normalizedName,
		RadarrBluray720p, RadarrHDTV720p, RadarrBluray1080p, RadarrHDTV1080p, RadarrBluray2160p,
		RadarrSDTV); done {
		result.Quality = q
	}
	return result
}

func pick(cond bool, yes, no Quality) Quality {
	if cond {
		return yes
	}
	return no
}

// pdtvQuality is the pdtv/sdtv/dsr/tvrip branch, identical in both apps; it always
// decides.
func pdtvQuality(result *Model, resolution Resolution, normalizedName string, hdtv1080p, hdtv720p, sdtv Quality) (Quality, bool) {
	if resolution == R1080p || containsIgnoreCase(normalizedName, "1080p") {
		return hdtv1080p, true
	}
	if resolution == R720p || containsIgnoreCase(normalizedName, "720p") {
		return hdtv720p, true
	}
	if arr.IsMatch(highDefPdtvRe, normalizedName) {
		result.ResolutionDetectionSource = DetectedName
		return hdtv720p, true
	}
	return sdtv, true
}

// animeWebDL is the AnimeWebDlRegex branch, identical in both apps.
func animeWebDL(result *Model, resolution Resolution, normalizedName string, q480, q1080, q2160, q720 Quality) {
	result.SourceDetectionSource = DetectedName
	switch {
	case isSD(resolution) || containsIgnoreCase(normalizedName, "480p"):
		result.ResolutionDetectionSource = DetectedName
		result.Quality = q480
	case resolution == R1080p || containsIgnoreCase(normalizedName, "1080p"):
		result.ResolutionDetectionSource = DetectedName
		result.Quality = q1080
	case resolution == R2160p || containsIgnoreCase(normalizedName, "2160p"):
		result.ResolutionDetectionSource = DetectedName
		result.Quality = q2160
	default:
		result.Quality = q720
	}
}

// byResolution is the "resolution known, source from remux or extension" block.
func byResolution(result *Model, resolution Resolution, find func(int, Quality) Quality, hdtv2160p, hdtv1080p, hdtv720p, sdtv Quality) (Quality, bool) {
	switch {
	case resolution == R2160p:
		result.ResolutionDetectionSource = DetectedName
		return find(2160, hdtv2160p), true
	case resolution == R1080p:
		result.ResolutionDetectionSource = DetectedName
		return find(1080, hdtv1080p), true
	case resolution == R720p:
		result.ResolutionDetectionSource = DetectedName
		return find(720, hdtv720p), true
	case isSD(resolution):
		result.ResolutionDetectionSource = DetectedName
		return find(480, sdtv), true
	}
	return Quality{}, false
}

// res848 is the "848x480" branch; its "dvd" check is case-sensitive in both apps.
func res848(result *Model, normalizedName string, dvd, bluray480p, sdtv Quality) {
	result.ResolutionDetectionSource = DetectedName
	switch {
	case strings.Contains(normalizedName, "dvd"):
		result.SourceDetectionSource = DetectedName
		result.Quality = dvd
	case containsIgnoreCase(normalizedName, "bluray"):
		result.SourceDetectionSource = DetectedName
		result.Quality = bluray480p
	default:
		result.Quality = sdtv
	}
}

// tailChecks is the end of ParseQualityName, identical in both apps: the bare
// resolutions, "blurayNNNp" and OtherSourceRegex.
func tailChecks(result *Model, normalizedName string, bluray720p, hdtv720p, bluray1080p, hdtv1080p, bluray2160p, sdtv Quality) (Quality, bool) {
	if containsIgnoreCase(normalizedName, "1280x720") {
		result.ResolutionDetectionSource = DetectedName
		if containsIgnoreCase(normalizedName, "bluray") {
			result.SourceDetectionSource = DetectedName
			return bluray720p, true
		}
		return hdtv720p, true
	}
	if containsIgnoreCase(normalizedName, "1920x1080") {
		result.ResolutionDetectionSource = DetectedName
		if containsIgnoreCase(normalizedName, "bluray") {
			result.SourceDetectionSource = DetectedName
			return bluray1080p, true
		}
		return hdtv1080p, true
	}
	for _, c := range []struct {
		s string
		q Quality
	}{{"bluray720p", bluray720p}, {"bluray1080p", bluray1080p}, {"bluray2160p", bluray2160p}} {
		if containsIgnoreCase(normalizedName, c.s) {
			result.SourceDetectionSource = DetectedName
			result.ResolutionDetectionSource = DetectedName
			return c.q, true
		}
	}

	// OtherSourceMatch
	if m := arr.Match(otherSourceRe, normalizedName); m != nil {
		var q Quality
		switch {
		case ok(m, "sdtv"):
			q = sdtv
		case ok(m, "hdtv"):
			q = hdtv720p
		default:
			return Quality{}, false
		}
		result.SourceDetectionSource = DetectedName
		return q, true
	}
	return Quality{}, false
}

// parseResolution is ParseResolution (same logic in both apps).
func parseResolution(re *regexp2.Regexp, name string) Resolution {
	m := arr.Match(re, name)
	alt := arr.Match(alternativeResolutionRe, name)
	if m == nil && alt == nil {
		return ResolutionUnknown
	}
	switch {
	case ok(m, "R360p"):
		return R360p
	case ok(m, "R480p"):
		return R480p
	case ok(m, "R540p"):
		return R540p
	case ok(m, "R576p"):
		return R576p
	case ok(m, "R720p"):
		return R720p
	case ok(m, "R1080p"):
		return R1080p
	case ok(m, "R2160p"), ok(alt, "R2160p"):
		return R2160p
	}
	return ResolutionUnknown
}

// parseModifiers is ParseQualityModifiers: version, PROPER, REPACK and REAL.
func parseModifiers(versionRe *regexp2.Regexp, name, normalizedName string) Model {
	result := newModel()

	vm := arr.Match(versionRe, normalizedName)
	version := 0
	if vm != nil {
		version, _ = strconv.Atoi(arr.Val(arr.Group(vm, "version")))
		result.Revision.Version = version
		result.RevisionDetectionSource = DetectedName
	}

	if arr.IsMatch(properRe, normalizedName) {
		result.Revision.Version = 2
		if vm != nil {
			result.Revision.Version = version + 1
		}
		result.RevisionDetectionSource = DetectedName
	}

	if arr.IsMatch(repackRe, normalizedName) {
		result.Revision.Version = 2
		if vm != nil {
			result.Revision.Version = version + 1
		}
		result.Revision.IsRepack = true
		result.RevisionDetectionSource = DetectedName
	}

	// TODO (upstream): re-enable this when we have a reliable way to determine real.
	// TODO (upstream): only treat it as a real if it comes AFTER the season/episode number.
	if n := len(arr.Matches(realRe, name)); n > 0 {
		result.Revision.Real = n
		result.RevisionDetectionSource = DetectedName
	}

	return result
}
