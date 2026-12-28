// Package core defines the types and contracts shared by every media kind.
package core

import (
	"fmt"
	"time"
)

// MediaKind identifies the media kind plugin.
type MediaKind string

const (
	KindMovie MediaKind = "movie"
	KindTV    MediaKind = "tv"
	KindMusic MediaKind = "music"
	KindBook  MediaKind = "book"
	KindGame  MediaKind = "game" // Extra["platform"] holds the platform slug (internal/media/platform)
)

// Kinds lists every known media kind in display order.
var Kinds = []MediaKind{KindMovie, KindTV, KindMusic, KindBook, KindGame}

// Valid reports whether k is a known media kind.
func (k MediaKind) Valid() bool {
	for _, v := range Kinds {
		if v == k {
			return true
		}
	}
	return false
}

// SourceRef points to something downloadable. Its scheme selects the Downloader:
// magnet:/torrent, nzb, tg://<channel_id>/<msg_id>, http(s).
type SourceRef string

// Item is the normalised unit that pollers store in index.db.
type Item struct {
	ID          int64 // row id in index.db (0 when not stored yet)
	SourceID    int64
	GUID        string
	Title       string
	Size        int64
	PublishedAt time.Time
	Ref         SourceRef
	InfoURL     string
	Seeders     int
	Category    int // Newznab/Torznab category hint (2000 movies, 5000 TV...), 0 = unknown
	Parsed      Parsed
}

// Parsed is the result of parsing a release title.
type Parsed struct {
	Kind       MediaKind
	Title      string
	AltTitles  []string // other titles the name gives: "Animales (Animals)", "El arca / The Ark"
	Year       int
	Season     int
	Episode    int
	Episodes   []int // multi-episode releases (S01E01E02); Episode is the first one
	FullSeason bool
	AirDate    string // daily series, YYYY-MM-DD
	Absolute   int    // anime absolute episode number
	Artist     string // music
	Author     string // books
	Platform   string // games: platform slug (internal/media/platform), "" = unknown
	Quality    string
	Codec      string
	Audio      string // audio codec and channels: "DTS-HD MA 5.1", "AAC 2.0"
	Lang       string
	Subs       string // subtitles: a language code, "multi", or "yes" when the language is unknown
	Group      string
	Proper     bool
}

// Release is a candidate Item for a concrete entity.
type Release struct {
	Item
	EntityID int64
	Score    int
	// MinSeedDays is the source's minimum seeding when it was grabbed (private trackers'
	// hit-and-run rules): the torrent is not removed from the client before that.
	MinSeedDays int `json:",omitempty"`
}

// Rejection explains why the decider discarded a release.
type Rejection struct {
	Release Release
	Reason  string
}

// Wanted is a monitored entity without a file or below the cutoff.
type Wanted struct {
	EntityID       int64
	Kind           MediaKind
	ProfileID      int64
	CurrentQuality string // empty when there is no file
}

// JobState is the state of a download job (persistent state machine).
type JobState string

const (
	StateWanted      JobState = "wanted"
	StateSearching   JobState = "searching"
	StateGrabbed     JobState = "grabbed"
	StateDownloading JobState = "downloading"
	StateDownloaded  JobState = "downloaded"
	StateVerifying   JobState = "verifying"
	StateUnpacking   JobState = "unpacking"
	StateImporting   JobState = "importing"
	StateImported    JobState = "imported"
	StateFailed      JobState = "failed"
)

var transitions = map[JobState][]JobState{
	StateWanted:      {StateSearching},
	StateSearching:   {StateGrabbed, StateWanted},
	StateGrabbed:     {StateDownloading},
	StateDownloading: {StateDownloaded},
	StateDownloaded:  {StateVerifying},
	StateVerifying:   {StateUnpacking},
	StateUnpacking:   {StateImporting},
	StateImporting:   {StateImported},
	StateFailed:      {StateWanted},
}

// Final reports whether no further transitions are expected from s.
func (s JobState) Final() bool { return s == StateImported || s == StateFailed }

// CanTransition reports whether a job may move from one state to another.
// Any non-final state may move to failed.
func CanTransition(from, to JobState) bool {
	if to == StateFailed {
		return from != StateImported && from != StateFailed
	}
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

// Job is a download in progress for an entity.
type Job struct {
	ID        int64
	EntityID  int64
	Kind      MediaKind
	Release   Release
	State     JobState
	Client    string // download client name
	ClientRef string // id inside the download client
	Path      string // local path once the download has finished
	Progress  float64
	Error     string
	Files     []string // media files produced by the unpack step
	Imported  []string // destination paths written by the import step
	UpdatedAt time.Time
	CreatedAt time.Time
}

// Move changes the state after validating the transition.
func (j *Job) Move(to JobState) error {
	if !CanTransition(j.State, to) {
		return fmt.Errorf("invalid transition: %s → %s", j.State, to)
	}
	j.State = to
	j.UpdatedAt = time.Now()
	return nil
}
