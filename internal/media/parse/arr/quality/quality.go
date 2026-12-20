// Ported from Sonarr and Radarr (GPL-3.0):
//
//	Sonarr a9236f8c8240f11fdc55a66b359a277e34677c4e
//	  src/NzbDrone.Core/Qualities/{Quality,QualitySource,QualityModel,Revision,QualityFinder,QualityDetectionSource}.cs
//	  src/NzbDrone.Core/MediaFiles/MediaFileExtensions.cs
//	Radarr 9deb1d9d5e6db63a3e072b16a21a49554516e47e
//	  src/NzbDrone.Core/Qualities/{Quality,QualitySource,Modifier,QualityModel,Revision,QualityFinder,QualityDetectionSource}.cs
//	  src/NzbDrone.Core/MediaFiles/MediaFileExtensions.cs
//
// Copyright (c) Team Sonarr / Team Radarr; ported to Go for arrgo.

// Package quality is a port of the quality parsers of Sonarr (ParseTV) and Radarr
// (ParseMovie): source, resolution, modifier and revision (PROPER/REPACK/REAL/vN) of a
// release name, with the upstream quality names, plus a mapping to arrgo's own scale
// (Model.Arrgo).
package quality

import "strings"

// Source is where a release comes from. It merges Sonarr's and Radarr's QualitySource
// enums; the fallback ordering each app uses lives in sonarrSourceRank/radarrSourceRank.
type Source string

// Sources (Sonarr name / Radarr name).
const (
	SourceUnknown   Source = "unknown"   // Unknown / UNKNOWN
	SourceCam       Source = "cam"       // - / CAM
	SourceTelesync  Source = "telesync"  // - / TELESYNC
	SourceTelecine  Source = "telecine"  // - / TELECINE
	SourceWorkprint Source = "workprint" // - / WORKPRINT
	SourceTV        Source = "tv"        // Television / TV
	SourceTVRaw     Source = "tvraw"     // TelevisionRaw / -
	SourceWebDL     Source = "webdl"     // Web / WEBDL
	SourceWebRip    Source = "webrip"    // WebRip / WEBRIP
	SourceDVD       Source = "dvd"       // DVD / DVD
	SourceBluray    Source = "bluray"    // Bluray / BLURAY
	SourceBlurayRaw Source = "blurayraw" // BlurayRaw / -
)

// Upstream enum order of the sources (QualityFinder compares sources with >=).
var (
	sonarrSourceRank = map[Source]int{
		SourceUnknown: 0, SourceTV: 1, SourceTVRaw: 2, SourceWebDL: 3, SourceWebRip: 4,
		SourceDVD: 5, SourceBluray: 6, SourceBlurayRaw: 7,
	}
	radarrSourceRank = map[Source]int{
		SourceUnknown: 0, SourceCam: 1, SourceTelesync: 2, SourceTelecine: 3, SourceWorkprint: 4,
		SourceDVD: 5, SourceTV: 6, SourceWebDL: 7, SourceWebRip: 8, SourceBluray: 9,
	}
)

// Modifier is Radarr's quality modifier (Sonarr has none: always ModifierNone).
type Modifier string

// Modifiers (Radarr Modifier enum).
const (
	ModifierNone     Modifier = ""
	ModifierRegional Modifier = "regional"
	ModifierScreener Modifier = "screener"
	ModifierRawHD    Modifier = "rawhd"
	ModifierBRDisk   Modifier = "brdisk"
	ModifierRemux    Modifier = "remux"
)

// Resolution is the upstream Resolution enum of QualityParser.cs.
type Resolution int

// Resolutions.
const (
	ResolutionUnknown Resolution = 0
	R360p             Resolution = 360
	R480p             Resolution = 480
	R540p             Resolution = 540
	R576p             Resolution = 576
	R720p             Resolution = 720
	R1080p            Resolution = 1080
	R2160p            Resolution = 2160
)

// DetectionSource tells where a part of the quality was found (QualityDetectionSource).
type DetectionSource int

// Detection sources.
const (
	DetectedUnknown DetectionSource = iota
	DetectedName
	DetectedExtension
	DetectedMediaInfo
)

// Quality is one upstream quality definition. Two qualities are the same when their
// names are equal (ID is the upstream id, which differs between Sonarr and Radarr).
type Quality struct {
	ID         int
	Name       string
	Source     Source
	Resolution int
	Modifier   Modifier
}

func (q Quality) String() string { return q.Name }

// Revision is the release revision: Version 1 is the first release, 2+ a PROPER,
// REPACK or vN; Real counts the REAL tags.
type Revision struct {
	Version  int
	Real     int
	IsRepack bool
}

// Model is QualityModel: the parsed quality and how it was detected. Resolution is the
// resolution read from the name (ResolutionUnknown if none), kept so Arrgo can place
// a BR-DISK; it is not part of the upstream model.
type Model struct {
	Quality                   Quality
	Revision                  Revision
	Resolution                Resolution
	SourceDetectionSource     DetectionSource
	ResolutionDetectionSource DetectionSource
	ModifierDetectionSource   DetectionSource // Radarr only
	RevisionDetectionSource   DetectionSource
}

func newModel() Model {
	return Model{Quality: Unknown, Revision: Revision{Version: 1}}
}

// Unknown is the same in both apps.
var Unknown = Quality{0, "Unknown", SourceUnknown, 0, ModifierNone}

// Sonarr qualities (Qualities/Quality.cs).
var (
	SonarrSDTV             = Quality{1, "SDTV", SourceTV, 480, ModifierNone}
	SonarrDVD              = Quality{2, "DVD", SourceDVD, 480, ModifierNone}
	SonarrWEBDL1080p       = Quality{3, "WEBDL-1080p", SourceWebDL, 1080, ModifierNone}
	SonarrHDTV720p         = Quality{4, "HDTV-720p", SourceTV, 720, ModifierNone}
	SonarrWEBDL720p        = Quality{5, "WEBDL-720p", SourceWebDL, 720, ModifierNone}
	SonarrBluray720p       = Quality{6, "Bluray-720p", SourceBluray, 720, ModifierNone}
	SonarrBluray1080p      = Quality{7, "Bluray-1080p", SourceBluray, 1080, ModifierNone}
	SonarrWEBDL480p        = Quality{8, "WEBDL-480p", SourceWebDL, 480, ModifierNone}
	SonarrHDTV1080p        = Quality{9, "HDTV-1080p", SourceTV, 1080, ModifierNone}
	SonarrRAWHD            = Quality{10, "Raw-HD", SourceTVRaw, 1080, ModifierNone}
	SonarrWEBRip480p       = Quality{12, "WEBRip-480p", SourceWebRip, 480, ModifierNone}
	SonarrBluray480p       = Quality{13, "Bluray-480p", SourceBluray, 480, ModifierNone}
	SonarrWEBRip720p       = Quality{14, "WEBRip-720p", SourceWebRip, 720, ModifierNone}
	SonarrWEBRip1080p      = Quality{15, "WEBRip-1080p", SourceWebRip, 1080, ModifierNone}
	SonarrHDTV2160p        = Quality{16, "HDTV-2160p", SourceTV, 2160, ModifierNone}
	SonarrWEBRip2160p      = Quality{17, "WEBRip-2160p", SourceWebRip, 2160, ModifierNone}
	SonarrWEBDL2160p       = Quality{18, "WEBDL-2160p", SourceWebDL, 2160, ModifierNone}
	SonarrBluray2160p      = Quality{19, "Bluray-2160p", SourceBluray, 2160, ModifierNone}
	SonarrBluray1080pRemux = Quality{20, "Bluray-1080p Remux", SourceBlurayRaw, 1080, ModifierNone}
	SonarrBluray2160pRemux = Quality{21, "Bluray-2160p Remux", SourceBlurayRaw, 2160, ModifierNone}
	SonarrBluray576p       = Quality{22, "Bluray-576p", SourceBluray, 576, ModifierNone}
)

// SonarrAll is Quality.All of Sonarr, in its order.
var SonarrAll = []Quality{
	Unknown, SonarrSDTV, SonarrDVD, SonarrWEBRip480p, SonarrWEBDL480p, SonarrBluray480p,
	SonarrBluray576p, SonarrHDTV720p, SonarrWEBRip720p, SonarrWEBDL720p, SonarrBluray720p,
	SonarrBluray1080p, SonarrHDTV1080p, SonarrWEBRip1080p, SonarrWEBDL1080p, SonarrRAWHD,
	SonarrHDTV2160p, SonarrWEBRip2160p, SonarrWEBDL2160p, SonarrBluray2160p,
	SonarrBluray1080pRemux, SonarrBluray2160pRemux,
}

// Radarr qualities (Qualities/Quality.cs).
var (
	RadarrWORKPRINT   = Quality{24, "WORKPRINT", SourceWorkprint, 0, ModifierNone}
	RadarrCAM         = Quality{25, "CAM", SourceCam, 0, ModifierNone}
	RadarrTELESYNC    = Quality{26, "TELESYNC", SourceTelesync, 0, ModifierNone}
	RadarrTELECINE    = Quality{27, "TELECINE", SourceTelecine, 0, ModifierNone}
	RadarrDVDSCR      = Quality{28, "DVDSCR", SourceDVD, 480, ModifierScreener}
	RadarrREGIONAL    = Quality{29, "REGIONAL", SourceDVD, 480, ModifierRegional}
	RadarrSDTV        = Quality{1, "SDTV", SourceTV, 480, ModifierNone}
	RadarrDVD         = Quality{2, "DVD", SourceDVD, 0, ModifierNone}
	RadarrDVDR        = Quality{23, "DVD-R", SourceDVD, 480, ModifierRemux}
	RadarrHDTV720p    = Quality{4, "HDTV-720p", SourceTV, 720, ModifierNone}
	RadarrHDTV1080p   = Quality{9, "HDTV-1080p", SourceTV, 1080, ModifierNone}
	RadarrHDTV2160p   = Quality{16, "HDTV-2160p", SourceTV, 2160, ModifierNone}
	RadarrWEBDL480p   = Quality{8, "WEBDL-480p", SourceWebDL, 480, ModifierNone}
	RadarrWEBDL720p   = Quality{5, "WEBDL-720p", SourceWebDL, 720, ModifierNone}
	RadarrWEBDL1080p  = Quality{3, "WEBDL-1080p", SourceWebDL, 1080, ModifierNone}
	RadarrWEBDL2160p  = Quality{18, "WEBDL-2160p", SourceWebDL, 2160, ModifierNone}
	RadarrBluray480p  = Quality{20, "Bluray-480p", SourceBluray, 480, ModifierNone}
	RadarrBluray576p  = Quality{21, "Bluray-576p", SourceBluray, 576, ModifierNone}
	RadarrBluray720p  = Quality{6, "Bluray-720p", SourceBluray, 720, ModifierNone}
	RadarrBluray1080p = Quality{7, "Bluray-1080p", SourceBluray, 1080, ModifierNone}
	RadarrBluray2160p = Quality{19, "Bluray-2160p", SourceBluray, 2160, ModifierNone}
	RadarrRemux1080p  = Quality{30, "Remux-1080p", SourceBluray, 1080, ModifierRemux}
	RadarrRemux2160p  = Quality{31, "Remux-2160p", SourceBluray, 2160, ModifierRemux}
	RadarrBRDISK      = Quality{22, "BR-DISK", SourceBluray, 1080, ModifierBRDisk}
	RadarrRAWHD       = Quality{10, "Raw-HD", SourceTV, 1080, ModifierRawHD}
	RadarrWEBRip480p  = Quality{12, "WEBRip-480p", SourceWebRip, 480, ModifierNone}
	RadarrWEBRip720p  = Quality{14, "WEBRip-720p", SourceWebRip, 720, ModifierNone}
	RadarrWEBRip1080p = Quality{15, "WEBRip-1080p", SourceWebRip, 1080, ModifierNone}
	RadarrWEBRip2160p = Quality{17, "WEBRip-2160p", SourceWebRip, 2160, ModifierNone}
)

// RadarrAll is Quality.All of Radarr, in its order.
var RadarrAll = []Quality{
	Unknown, RadarrWORKPRINT, RadarrCAM, RadarrTELESYNC, RadarrTELECINE, RadarrDVDSCR,
	RadarrREGIONAL, RadarrSDTV, RadarrDVD, RadarrDVDR, RadarrHDTV720p, RadarrHDTV1080p,
	RadarrHDTV2160p, RadarrWEBDL480p, RadarrWEBDL720p, RadarrWEBDL1080p, RadarrWEBDL2160p,
	RadarrWEBRip480p, RadarrWEBRip720p, RadarrWEBRip1080p, RadarrWEBRip2160p,
	RadarrBluray480p, RadarrBluray576p, RadarrBluray720p, RadarrBluray1080p,
	RadarrBluray2160p, RadarrRemux1080p, RadarrRemux2160p, RadarrBRDISK, RadarrRAWHD,
}

// sonarrFind is Sonarr's QualityFinder.FindBySourceAndResolution.
func sonarrFind(source Source, resolution int) Quality {
	for _, q := range SonarrAll {
		if q.Source == source && q.Resolution == resolution {
			return q
		}
	}
	// Handle 576p releases that have a Television or Web source, so they don't get
	// rolled up to Bluray 576p.
	if resolution < 720 {
		switch source {
		case SourceTV:
			return SonarrSDTV
		case SourceWebDL:
			return SonarrWEBDL480p
		case SourceWebRip:
			return SonarrWEBRip480p
		}
	}
	return nearest(SonarrAll, sonarrSourceRank, source, resolution, nil)
}

// radarrFind is Radarr's QualityFinder.FindBySourceAndResolution.
func radarrFind(source Source, resolution int, modifier Modifier) Quality {
	for _, q := range RadarrAll {
		if q.Source == source && q.Resolution == resolution && q.Modifier == modifier {
			return q
		}
	}
	// Source and modifier match for qualities with an unknown resolution.
	var unknownRes []Quality
	for _, q := range RadarrAll {
		if q.Source == source && q.Resolution == 0 && q.Modifier == modifier && q.Name != Unknown.Name {
			unknownRes = append(unknownRes, q)
		}
	}
	if len(unknownRes) == 1 {
		return unknownRes[0]
	}
	for _, q := range unknownRes {
		if radarrSourceRank[q.Source] >= radarrSourceRank[source] {
			return q
		}
	}
	return nearest(RadarrAll, radarrSourceRank, source, resolution, &modifier)
}

// nearest is the shared fallback of both finders: the qualities with that resolution
// (and modifier, for Radarr) ordered by source, the first whose source is >= source.
func nearest(all []Quality, rank map[Source]int, source Source, resolution int, modifier *Modifier) Quality {
	var cands []Quality
	for _, q := range all {
		if q.Resolution == resolution && (modifier == nil || q.Modifier == *modifier) {
			cands = append(cands, q)
		}
	}
	// Stable insertion sort by source rank (LINQ OrderBy is stable).
	for i := 1; i < len(cands); i++ {
		for j := i; j > 0 && rank[cands[j].Source] < rank[cands[j-1].Source]; j-- {
			cands[j], cands[j-1] = cands[j-1], cands[j]
		}
	}
	for _, q := range cands {
		if rank[q.Source] >= rank[source] {
			return q
		}
	}
	return Unknown
}

// mediaFileExtensions is MediaFileExtensions.FileExtensions; the only differences
// between the apps are .mkv/.mk3d/.ts/.wtv, applied in extensionQuality.
var mediaFileExtensions = map[string]string{
	// Unknown
	".webm": "Unknown",

	// SDTV
	".m4v": "SDTV", ".3gp": "SDTV", ".nsv": "SDTV", ".ty": "SDTV", ".strm": "SDTV",
	".rm": "SDTV", ".rmvb": "SDTV", ".m3u": "SDTV", ".ifo": "SDTV", ".mov": "SDTV",
	".qt": "SDTV", ".divx": "SDTV", ".xvid": "SDTV", ".bivx": "SDTV", ".nrg": "SDTV",
	".pva": "SDTV", ".wmv": "SDTV", ".asf": "SDTV", ".asx": "SDTV", ".ogm": "SDTV",
	".ogv": "SDTV", ".m2v": "SDTV", ".avi": "SDTV", ".bin": "SDTV", ".dat": "SDTV",
	".dvr-ms": "SDTV", ".mpg": "SDTV", ".mpeg": "SDTV", ".mp4": "SDTV", ".avc": "SDTV",
	".vp3": "SDTV", ".svq3": "SDTV", ".nuv": "SDTV", ".viv": "SDTV", ".dv": "SDTV",
	".fli": "SDTV", ".flv": "SDTV", ".wpl": "SDTV",

	// DVD
	".img": "DVD", ".iso": "DVD", ".vob": "DVD",

	// Bluray
	".m2ts": "Bluray-720p",
}

var (
	sonarrExtensions = map[string]string{".mkv": "HDTV-720p", ".ts": "HDTV-720p", ".wtv": "HDTV-720p"}
	radarrExtensions = map[string]string{".mkv": "WEBDL-720p", ".mk3d": "WEBDL-720p", ".ts": "SDTV", ".wtv": "SDTV"}
)

func extensionQuality(all []Quality, appSpecific map[string]string, ext string) Quality {
	ext = strings.ToLower(ext) // StringComparer.OrdinalIgnoreCase
	name, ok := appSpecific[ext]
	if !ok {
		name, ok = mediaFileExtensions[ext]
	}
	if !ok {
		return Unknown
	}
	for _, q := range all {
		if q.Name == name {
			return q
		}
	}
	return Unknown
}

// FromExtensionTV is Sonarr's MediaFileExtensions.GetQualityForExtension (ext with
// its dot, e.g. ".mkv"; case-insensitive).
func FromExtensionTV(ext string) Quality { return extensionQuality(SonarrAll, sonarrExtensions, ext) }

// FromExtensionMovie is Radarr's MediaFileExtensions.GetQualityForExtension.
func FromExtensionMovie(ext string) Quality {
	return extensionQuality(RadarrAll, radarrExtensions, ext)
}

// pathExtension is .NET Path.GetExtension on Unix: from the last '.' after the last
// '/', "" when there is none or it is the last character.
func pathExtension(p string) string {
	i := strings.LastIndexByte(p, '.')
	if i < 0 || i == len(p)-1 || strings.LastIndexByte(p, '/') > i {
		return ""
	}
	return p[i:]
}

// getPathExtension is NzbDrone.Common's string.GetPathExtension (no separator check).
func getPathExtension(p string) string {
	i := strings.LastIndexByte(p, '.')
	if i < 0 || i == len(p)-1 {
		return ""
	}
	return p[i:]
}
