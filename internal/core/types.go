// Package core define los tipos y contratos comunes a todos los tipos de medio.
package core

import (
	"fmt"
	"time"
)

// MediaKind identifica el plugin de tipo de medio.
type MediaKind string

const (
	KindMovie MediaKind = "movie"
	KindTV    MediaKind = "tv"
	KindMusic MediaKind = "music"
	KindBook  MediaKind = "book"
)

// SourceRef apunta a algo descargable. El esquema decide el Downloader:
// magnet:/torrent, nzb, tg://<channel_id>/<msg_id>, http(s).
type SourceRef string

// Item es la unidad normalizada que guardan los pollers en index.db.
type Item struct {
	SourceID    int64
	GUID        string
	Title       string
	Size        int64
	PublishedAt time.Time
	Ref         SourceRef
	Parsed      Parsed
}

// Parsed es el resultado del parser sobre el título.
type Parsed struct {
	Kind    MediaKind
	Title   string
	Year    int
	Season  int
	Episode int
	Quality string
	Codec   string
	Lang    string
	Group   string
	Proper  bool
}

// Release es un Item candidato para una entidad concreta.
type Release struct {
	Item
	EntityID int64
	Score    int
}

// Rejection explica por qué el decisor descartó una release.
type Rejection struct {
	Release Release
	Reason  string
}

// Wanted es una entidad monitorizada sin fichero o por debajo del cutoff.
type Wanted struct {
	EntityID       int64
	Kind           MediaKind
	ProfileID      int64
	CurrentQuality string // vacío si no hay fichero
}

// JobState es el estado de un job de descarga (máquina de estados persistente).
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

// CanTransition dice si se puede pasar de un estado a otro.
// Cualquier estado no final puede ir a failed.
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

// Job es una descarga en curso para una entidad.
type Job struct {
	ID        int64
	EntityID  int64
	Release   Release
	State     JobState
	ClientRef string // id en el cliente de descarga
	Path      string // ruta local al terminar la descarga
	Error     string
	UpdatedAt time.Time
}

// Move cambia el estado validando la transición.
func (j *Job) Move(to JobState) error {
	if !CanTransition(j.State, to) {
		return fmt.Errorf("transición no válida: %s → %s", j.State, to)
	}
	j.State = to
	j.UpdatedAt = time.Now()
	return nil
}
