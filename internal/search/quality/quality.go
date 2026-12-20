// Package quality implements quality profiles: an ordered list plus min, max and cutoff.
//
// Upgrade rule: only when the candidate quality is strictly higher than the current one,
// lies inside [min, max] and the current one has not reached the cutoff.
package quality

import (
	"errors"
	"fmt"
)

// Default scales, lowest to highest.
var (
	VideoScale = []string{"SDTV", "DVD", "HDTV-720p", "WEBRip-720p", "WEBDL-720p", "Bluray-720p",
		"HDTV-1080p", "WEBRip-1080p", "WEBDL-1080p", "Bluray-1080p", "Remux-1080p",
		"HDTV-2160p", "WEBRip-2160p", "WEBDL-2160p", "Bluray-2160p", "Remux-2160p"}
	MusicScale = []string{"MP3-192", "MP3-320", "FLAC", "FLAC-24bit"}
	BookScale  = []string{"pdf", "mobi", "azw3", "epub"}
	// GameScale: missing content, compressed installer, scene release, full image,
	// DRM-free installer, image matching a No-Intro / Redump DAT (see internal/media/parse/game.go).
	GameScale = []string{"Rip", "Repack", "Scene", "Image", "DRM-free", "Verified"}
)

// ScaleFor returns the default scale for a media kind.
func ScaleFor(kind string) []string {
	switch kind {
	case "music":
		return MusicScale
	case "book":
		return BookScale
	case "game":
		return GameScale
	default:
		return VideoScale
	}
}

// SizeLimit bounds the size of a release of one quality, in MB per minute of runtime
// (video) or MB in total (music and books, where runtime is unknown).
type SizeLimit struct {
	Quality string  `yaml:"quality" json:"quality"`
	MinMB   float64 `yaml:"min" json:"min"` // 0 = no lower bound
	MaxMB   float64 `yaml:"max" json:"max"` // 0 = no upper bound
}

// Preferences break ties between releases of the same quality.
type Preferences struct {
	Languages []string `yaml:"languages" json:"languages"` // e.g. [en, es]: earlier is better
	Codecs    []string `yaml:"codecs" json:"codecs"`       // e.g. [x265, x264]
	Groups    []string `yaml:"groups" json:"groups"`       // preferred release groups
	Blocked   []string `yaml:"blocked" json:"blocked"`     // words that reject a release (e.g. CAM, TS)
}

// Profile is a quality profile.
type Profile struct {
	Name      string      `yaml:"name" json:"name"`
	Kind      string      `yaml:"kind" json:"kind"`           // movie | tv | music | book | game (empty = video)
	Qualities []string    `yaml:"qualities" json:"qualities"` // lowest → highest
	Min       string      `yaml:"min" json:"min"`
	Max       string      `yaml:"max" json:"max"`
	Cutoff    string      `yaml:"cutoff" json:"cutoff"` // empty = Max
	Upgrades  bool        `yaml:"upgrades" json:"upgrades"`
	Sizes     []SizeLimit `yaml:"sizes" json:"sizes"`
	// DelayMin waits this long after the first candidate is published before grabbing a
	// release below the cutoff, so a better one can show up.
	DelayMin int         `yaml:"delay_minutes" json:"delay_minutes"`
	Prefer   Preferences `yaml:"prefer" json:"prefer"`
}

// Rank returns the position of q in the profile, or -1.
func (p Profile) Rank(q string) int {
	for i, v := range p.Qualities {
		if v == q {
			return i
		}
	}
	return -1
}

func (p Profile) bounds() (lo, hi, cut int) {
	lo, hi = 0, len(p.Qualities)-1
	if p.Min != "" {
		lo = p.Rank(p.Min)
	}
	if p.Max != "" {
		hi = p.Rank(p.Max)
	}
	cut = hi
	if p.Cutoff != "" {
		cut = p.Rank(p.Cutoff)
	}
	return
}

// Validate checks that min ≤ cutoff ≤ max and that they exist in the list.
func (p Profile) Validate() error {
	if len(p.Qualities) == 0 {
		return errors.New("profile without qualities")
	}
	seen := map[string]bool{}
	for _, q := range p.Qualities {
		if seen[q] {
			return fmt.Errorf("quality %q is repeated", q)
		}
		seen[q] = true
	}
	for _, q := range []string{p.Min, p.Max, p.Cutoff} {
		if q != "" && p.Rank(q) < 0 {
			return fmt.Errorf("quality %q is not in the profile list", q)
		}
	}
	lo, hi, cut := p.bounds()
	if lo > hi {
		return errors.New("min is higher than max")
	}
	if cut < lo || cut > hi {
		return errors.New("cutoff outside [min, max]")
	}
	for _, s := range p.Sizes {
		if p.Rank(s.Quality) < 0 {
			return fmt.Errorf("size limit for unknown quality %q", s.Quality)
		}
		if s.MaxMB > 0 && s.MinMB > s.MaxMB {
			return fmt.Errorf("size limit for %q: min above max", s.Quality)
		}
	}
	if p.DelayMin < 0 {
		return errors.New("delay cannot be negative")
	}
	return nil
}

// Allowed reports whether a quality lies inside [min, max].
func (p Profile) Allowed(q string) bool {
	r := p.Rank(q)
	if r < 0 {
		return false
	}
	lo, hi, _ := p.bounds()
	return r >= lo && r <= hi
}

// CutoffMet reports whether the current quality reached the cutoff (no more upgrades).
func (p Profile) CutoffMet(have string) bool {
	r := p.Rank(have)
	_, _, cut := p.bounds()
	return r >= cut
}

// Accept decides whether to download cand when holding have ("" = no file).
// proper means a PROPER/REPACK of the same quality.
func (p Profile) Accept(have, cand string, proper bool) (bool, string) {
	if !p.Allowed(cand) {
		return false, "quality outside [min, max]"
	}
	if have == "" {
		return true, "no file yet"
	}
	if !p.Upgrades {
		return false, "upgrades disabled"
	}
	if p.CutoffMet(have) {
		if proper && cand == have {
			return true, "proper of the same quality"
		}
		return false, "cutoff reached"
	}
	rh, rc := p.Rank(have), p.Rank(cand)
	switch {
	case rc > rh:
		return true, "upgrade"
	case rc == rh && proper:
		return true, "proper of the same quality"
	default:
		return false, "not better than the current one"
	}
}

// SizeOK checks a release size against the limits of its quality. minutes is the
// runtime for video (0 = unknown, limits are then treated as absolute MB).
func (p Profile) SizeOK(q string, bytes int64, minutes int) (bool, string) {
	for _, s := range p.Sizes {
		if s.Quality != q {
			continue
		}
		mb := float64(bytes) / (1 << 20)
		if minutes > 0 {
			mb /= float64(minutes)
		}
		if s.MinMB > 0 && mb < s.MinMB {
			return false, fmt.Sprintf("too small for %s (%.1f < %.1f)", q, mb, s.MinMB)
		}
		if s.MaxMB > 0 && mb > s.MaxMB {
			return false, fmt.Sprintf("too big for %s (%.1f > %.1f)", q, mb, s.MaxMB)
		}
	}
	return true, ""
}
