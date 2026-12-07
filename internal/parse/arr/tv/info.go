// Ported from Sonarr (GPL-3.0): src/NzbDrone.Core/Parser/Model/ParsedEpisodeInfo.cs and
// src/NzbDrone.Core/Parser/Model/SeriesTitleInfo.cs, commit
// a9236f8c8240f11fdc55a66b359a277e34677c4e. Quality, languages and the release group
// are parsed by other packages and are not part of this model.

package tv

import "strings"

// SeriesTitleInfo is Sonarr's SeriesTitleInfo.
type SeriesTitleInfo struct {
	Title            string
	TitleWithoutYear string
	Year             int      // 0 when the title has no year
	AllTitles        []string // nil unless the title holds several names
}

// EpisodeInfo is Sonarr's ParsedEpisodeInfo without quality, languages and release group.
type EpisodeInfo struct {
	ReleaseTitle    string
	SeriesTitle     string
	SeriesTitleInfo SeriesTitleInfo
	Seasons         []int
	Episodes        []int
	Absolute        []int
	SpecialAbsolute []float64
	AirDate         string // "2006-01-02", empty unless daily
	DailyPart       int    // 0 when absent (upstream int?)
	FullSeason      bool
	IsPartialSeason bool
	SeasonPart      int
	IsSeasonExtra   bool
	Special         bool
	IsMiniSeries    bool
	IsSplitEpisode  bool
	IsSeasonTitle   bool
	ReleaseHash     string
	// SubGroup is the anime [SubGroup] captured by the matching pattern. Upstream uses
	// it as the release group when present, otherwise ReleaseGroupParser's result.
	SubGroup      string
	ReleaseTokens string
	// Pattern is the Name of the title pattern that produced the result (empty for
	// ParseSeasonTitle results).
	Pattern string
}

func newEpisodeInfo() *EpisodeInfo {
	return &EpisodeInfo{
		Seasons:         []int{},
		Episodes:        []int{},
		Absolute:        []int{},
		SpecialAbsolute: []float64{},
	}
}

// IsMultiSeason is upstream's computed IsMultiSeason.
func (e *EpisodeInfo) IsMultiSeason() bool { return len(e.Seasons) > 1 }

// IsDaily is upstream's IsDaily.
func (e *EpisodeInfo) IsDaily() bool { return strings.TrimSpace(e.AirDate) != "" }

// IsAbsoluteNumbering is upstream's IsAbsoluteNumbering.
func (e *EpisodeInfo) IsAbsoluteNumbering() bool { return len(e.Absolute) > 0 }

// IsPossibleSpecialEpisode is upstream's IsPossibleSpecialEpisode.
func (e *EpisodeInfo) IsPossibleSpecialEpisode() bool {
	firstSeason := -1
	if len(e.Seasons) > 0 {
		firstSeason = e.Seasons[0]
	}
	noTitle := strings.TrimSpace(e.SeriesTitle) == ""
	return (strings.TrimSpace(e.AirDate) == "" && noTitle && (len(e.Episodes) == 0 || firstSeason == 0)) ||
		(!noTitle && e.Special) ||
		(len(e.Episodes) == 1 && e.Episodes[0] == 0)
}

// IsPossibleSceneSeasonSpecial is upstream's IsPossibleSceneSeasonSpecial.
func (e *EpisodeInfo) IsPossibleSceneSeasonSpecial() bool {
	firstSeason := 0
	if len(e.Seasons) > 0 {
		firstSeason = e.Seasons[0]
	}
	return firstSeason != 0 && len(e.Episodes) == 1 && e.Episodes[0] == 0
}

// ReleaseType is upstream's ReleaseType enum.
type ReleaseType int

// Release types, in upstream order.
const (
	ReleaseUnknown ReleaseType = iota
	ReleaseSingleEpisode
	ReleaseMultiEpisode
	ReleaseSeasonPack
	ReleaseMultiSeasonPack
)

// ReleaseType is upstream's ReleaseType property.
func (e *EpisodeInfo) ReleaseType() ReleaseType {
	switch {
	case len(e.Episodes) > 1 || len(e.Absolute) > 1:
		return ReleaseMultiEpisode
	case len(e.Episodes) == 1 || len(e.Absolute) == 1:
		return ReleaseSingleEpisode
	case e.FullSeason && e.IsMultiSeason():
		return ReleaseMultiSeasonPack
	case e.FullSeason:
		return ReleaseSeasonPack
	}
	return ReleaseUnknown
}
