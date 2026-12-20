// Ported from Sonarr and Radarr (GPL-3.0); this file is arrgo's own mapping of their
// quality names (upstream: src/NzbDrone.Core/Qualities/Quality.cs of Sonarr
// a9236f8c8240f11fdc55a66b359a277e34677c4e and Radarr
// 9deb1d9d5e6db63a3e072b16a21a49554516e47e).

package quality

// Arrgo maps the parsed quality onto arrgo's quality scale:
//
//	SDTV, DVD, HDTV-720p, WEBRip-720p, WEBDL-720p, Bluray-720p, HDTV-1080p,
//	WEBRip-1080p, WEBDL-1080p, Bluray-1080p, Remux-1080p, HDTV-2160p, WEBRip-2160p,
//	WEBDL-2160p, Bluray-2160p, Remux-2160p
//
// plus "CAM" for cams, telesyncs, telecines and workprints, and "" for Unknown.
func (m Model) Arrgo() string {
	switch m.Quality.Name {
	case "Unknown", "":
		return ""

	// Pre-release sources share one bucket.
	case "CAM", "TELESYNC", "TELECINE", "WORKPRINT":
		return "CAM"

	// SD sources. Sonarr ranks WEB 480p (WEBDL/WEBRip) just above SDTV and below DVD,
	// so they join SDTV; SD Blu-ray encodes (480p/576p) are disc sources ranked just
	// above DVD, so they join DVD, as do Radarr's DVD-R (a full DVD), DVDSCR (a DVD
	// screener) and REGIONAL (a regional DVD).
	case "SDTV", "WEBDL-480p", "WEBRip-480p":
		return "SDTV"
	case "DVD", "DVD-R", "DVDSCR", "REGIONAL", "Bluray-480p", "Bluray-576p":
		return "DVD"

	// Raw-HD is an untouched 1080i broadcast capture (MPEG-2 transport stream).
	case "Raw-HD":
		return "HDTV-1080p"

	// Remuxes: Sonarr calls them "Bluray-NNNNp Remux", Radarr "Remux-NNNNp".
	case "Bluray-1080p Remux", "Remux-1080p":
		return "Remux-1080p"
	case "Bluray-2160p Remux", "Remux-2160p":
		return "Remux-2160p"

	// A BR-DISK (full Blu-ray image) is at least remux quality: Remux of the resolution
	// in the name (Radarr fixes its BR-DISK at 1080p, so 1080p unless 2160p was read).
	case "BR-DISK":
		if m.Resolution == R2160p {
			return "Remux-2160p"
		}
		return "Remux-1080p"

	// The rest already have the same name on both scales.
	case "HDTV-720p", "WEBRip-720p", "WEBDL-720p", "Bluray-720p",
		"HDTV-1080p", "WEBRip-1080p", "WEBDL-1080p", "Bluray-1080p",
		"HDTV-2160p", "WEBRip-2160p", "WEBDL-2160p", "Bluray-2160p":
		return m.Quality.Name
	}
	return ""
}
