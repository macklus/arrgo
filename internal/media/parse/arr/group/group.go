// Ported from Sonarr and Radarr (GPL-3.0) to Go for arrgo.
//
//	Sonarr src/NzbDrone.Core/Parser/ReleaseGroupParser.cs (commit a9236f8c8240f11fdc55a66b359a277e34677c4e)
//	Radarr src/NzbDrone.Core/Parser/ReleaseGroupParser.cs (commit 9deb1d9d5e6db63a3e072b16a21a49554516e47e)
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

// Package group is a port of the release-group parsers of Sonarr (ParseTV) and Radarr
// (ParseMovie).
package group

import (
	"strconv"

	"github.com/dlclark/regexp2"

	"github.com/macklus/arrgo/internal/media/parse/arr"
)

// rules is one app's set of ReleaseGroupParser patterns.
type rules struct {
	movie                bool
	preSubstitution      []regexReplace
	releaseGroup         *regexp2.Regexp
	exceptionExact       *regexp2.Regexp
	exception            *regexp2.Regexp
	cleanReleaseGroup    regexReplace
	exactBeforeException bool // Radarr tries ExceptionReleaseGroupRegexExact first
}

// Identical in Sonarr and Radarr.
var (
	invalidReleaseGroupRegex = arr.Re(`^([se]\d+|[0-9a-f]{8})$`, true)

	animeReleaseGroupRegex = arr.Re(`^(?:\[(?<subgroup>(?!\s).+?(?<!\s))\](?:_|-|\s|\.)?)`, true)
)

var tv = rules{
	preSubstitution: preSubstitutionTV,

	releaseGroup: arr.Re(`-(?<releasegroup>[A-Za-zÀ-ÖØ-öø-ÿ0-9]+(?<part2>-[A-Za-zÀ-ÖØ-öø-ÿ0-9]+)?(?!.+?(?:HDTV|SDTV|480p|576p|720p|1080p|2160p)))(?<!(?:HDTV|SDTV|WEB-DL|Blu-Ray|480p|576p|720p|1080p|2160p|DTS-HD|DTS-X|DTS-MA|DTS-ES|-ES|-EN|-CAT|-GER|-FRA|-FRE|-ITA|\d{1,2}-bit|[ ._]\d{4}-\d{2}|-\d{2})(?:\k<part2>)?)(?:\b|[-._ ]|$)|[-._ ]\[(?<releasegroup>[A-Za-zÀ-ÖØ-öø-ÿ0-9]+)\]$`, true),

	// Handle Exception Release Groups that don't follow -RlsGrp; Manual List
	// name only...be very careful with this last; high chance of false positives
	exceptionExact: arr.Re(`(?:(?<releasegroup>Fight-BB|VARYG|E\.N\.D|KRaLiMaRKo|BluDragon|DarQ|KCRT|BEN[_. ]THE[_. ]MEN|TAoE|QxR|Vialle)\b)`, true),

	// groups whose releases end with RlsGroup) or RlsGroup]
	exception: arr.Re(`(?<=[._ \[])(?<releasegroup>(Joy|ImE|UTR|t3nzin|Anime Time|Project Angel|Hakata Ramen|HONE|Vyndros|SEV|Garshasp|Kappa|Natty|RCVR|SAMPA|YOGI|r00t|EDGE2020|Celdra)(?=\]|\)))`, true),

	cleanReleaseGroup: newRegexReplace(`^(.*?[-._ ](S\d+E\d+)[-._ ])|(-(RP|1|NZBGeek|\[N-Z-B\]|Obfuscated|Scrambled|sample|Pre|postbot|xpost|Rakuv[a-z0-9]*|WhiteRev|BUYMORE|AsRequested|AlternativeToRequested|GEROV|Z0iDS3N|Chamele0n|4P|4Planet|AlteZachen|RePACKPOST))+$`, "", true),
}

var movie = rules{
	movie:                true,
	exactBeforeException: true,

	releaseGroup: arr.Re(`-(?<releasegroup>[a-z0-9]+(?<part2>-[a-z0-9]+)?(?!.+?(?:480p|576p|720p|1080p|2160p)))(?<!(?:WEB-(DL|Rip)|Blu-Ray|480p|576p|720p|1080p|2160p|DTS-HD|DTS-X|DTS-MA|DTS-ES|-ES|-EN|-CAT|-ENG|-JAP|-GER|-FRA|-FRE|-ITA|-HDRip|\d{1,2}-bit|[ ._]\d{4}-\d{2}|-\d{2}|tmdb(id)?-(?<tmdbid>\d+)|(?<imdbid>tt\d{7,8}))(?:\k<part2>)?)(?:\b|[-._ ]|$)|[-._ ]\[(?<releasegroup>[a-z0-9]+)\]$`, true),

	// Handle Exception Release Groups that don't follow -RlsGrp; Manual List
	// name only...be very careful with this last; high chance of false positives
	exceptionExact: arr.Re(`\b(?<releasegroup>KRaLiMaRKo|E\.N\.D|D\-Z0N3|Koten_Gars|BluDragon|ZØNEHD|HQMUX|VARYG|YIFY|YTS(.(MX|LT|AG))?|TMd|Eml HDTeam|LMain|DarQ|BEN THE MEN|TAoE|QxR|126811)\b`, true),

	// groups whose releases end with RlsGroup) or RlsGroup]
	exception: arr.Re(`(?<=[._ \[])(?<releasegroup>(Silence|afm72|Panda|Ghost|MONOLITH|Tigole|Joy|ImE|UTR|t3nzin|Anime Time|Project Angel|Hakata Ramen|HONE|GiLG|Vyndros|SEV|Garshasp|Kappa|Natty|RCVR|SAMPA|YOGI|r00t|EDGE2020|RZeroX|FreetheFish|Anna|Bandi|Qman|theincognito|HDO|DusIctv|DHD|CtrlHD|-ZR-|ADC|XZVN|RH|Kametsu|Celdra)(?=\]|\)))`, true),

	cleanReleaseGroup: newRegexReplace(`(-(RP|1|NZBGeek|Obfuscated|Obfuscation|Scrambled|sample|Pre|postbot|xpost|Rakuv[a-z0-9]*|WhiteRev|BUYMORE|AsRequested|AlternativeToRequested|GEROV|Z0iDS3N|Chamele0n|4P|4Planet|AlteZachen|RePACKPOST))+$`, "", true),
}

// ParseTV is Sonarr's ReleaseGroupParser.ParseReleaseGroup; "" where upstream returns null.
func ParseTV(title string) string { return tv.parse(title) }

// ParseMovie is Radarr's ReleaseGroupParser.ParseReleaseGroup; "" where upstream returns null.
func ParseMovie(title string) string { return movie.parse(title) }

// lastGroup is `matches.OfType<Match>().Last().Groups["releasegroup"].Value`.
func lastGroup(re *regexp2.Regexp, title string) (string, bool) {
	ms := arr.Matches(re, title)
	if len(ms) == 0 {
		return "", false
	}
	return arr.Val(arr.Group(ms[len(ms)-1], "releasegroup")), true
}

func (r rules) parse(title string) string {
	title = trimSpace(title)
	title = removeFileExtension(title, r.movie)
	for _, rep := range r.preSubstitution {
		if rep.TryReplace(&title) {
			break
		}
	}

	title = websitePrefixRegex.Replace(title)
	title = cleanTorrentSuffixRegex.Replace(title)

	if m := arr.Match(animeReleaseGroupRegex, title); m != nil {
		return arr.Val(arr.Group(m, "subgroup"))
	}

	title = r.cleanReleaseGroup.Replace(title)

	first, second := r.exception, r.exceptionExact
	if r.exactBeforeException {
		first, second = second, first
	}
	if g, ok := lastGroup(first, title); ok {
		return g
	}
	if g, ok := lastGroup(second, title); ok {
		return g
	}

	if g, ok := lastGroup(r.releaseGroup, title); ok {
		// int.TryParse: a group that is a 32-bit integer is not a group.
		if _, err := strconv.ParseInt(g, 10, 32); err == nil {
			return ""
		}
		if arr.IsMatch(invalidReleaseGroupRegex, g) {
			return ""
		}
		return g
	}
	return ""
}
