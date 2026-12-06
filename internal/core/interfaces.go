package core

import (
	"context"
	"net/http"
)

// Query es una búsqueda activa (backlog, upgrade o manual).
type Query struct {
	Kind    MediaKind
	Text    string
	Year    int
	Season  int
	Episode int
	IDs     map[string]string // tmdb, imdb, tvdb, mbid, isbn
}

// Source es una fuente de items: Torznab, RSS, Telegram...
type Source interface {
	Name() string
	// Poll devuelve lo nuevo desde el cursor guardado.
	Poll(ctx context.Context, cursor string) (items []Item, next string, err error)
	// Search hace búsqueda activa (puede no estar soportada).
	Search(ctx context.Context, q Query) ([]Item, error)
}

// IndexRepo es el acceso a index.db.
type IndexRepo interface {
	Upsert(ctx context.Context, items []Item) error
	Find(ctx context.Context, q Query) ([]Item, error)
	Cursor(ctx context.Context, sourceID int64) (string, error)
	SetCursor(ctx context.Context, sourceID int64, cursor string) error
}

// Parser convierte títulos de release en Parsed. Uno por tipo de medio.
type Parser interface {
	Parse(title string) (Parsed, bool)
}

// Decider elige la mejor release para un Wanted.
type Decider interface {
	Pick(w Wanted, candidates []Release) (*Release, []Rejection)
}

// Progress es el estado de una descarga en el cliente.
type Progress struct {
	Done    bool
	Failed  bool
	Percent float64
	Path    string
	Message string
}

// Downloader envía y sigue descargas. Elegido por el esquema del SourceRef.
type Downloader interface {
	Handles(ref SourceRef) bool
	Add(ctx context.Context, r Release) (clientRef string, err error)
	Status(ctx context.Context, clientRef string) (Progress, error)
	Remove(ctx context.Context, clientRef string, deleteData bool) error
}

// Step es un paso del post-proceso (verify, unpack, probe, import, notify, cleanup).
type Step interface {
	Name() string
	Run(ctx context.Context, j *Job) error
}

// MetadataProvider resuelve entidades (TMDB, MusicBrainz, Open Library...).
// Orden de resolución: meta-*.db local → cache.db → API en vivo.
type MetadataProvider interface {
	Name() string
	Kinds() []MediaKind
	Lookup(ctx context.Context, q Query) ([]Entity, error)
	Get(ctx context.Context, providerID string) (*Entity, error)
}

// Entity es una película, serie, álbum o libro de la biblioteca.
type Entity struct {
	ID        int64
	Kind      MediaKind
	Title     string
	Year      int
	IDs       map[string]string
	ImageRefs map[string]string // poster, fanart: solo referencias
	Monitored bool
	ProfileID int64
}

// MediaServer avisa a Plex, Jellyfin, Emby o Kodi de rutas nuevas o cambiadas.
type MediaServer interface {
	Name() string
	Notify(ctx context.Context, paths []string) error
}

// Event es lo que se notifica (grab, import, upgrade, fallo, health).
type Event struct {
	Type    string
	Title   string
	Message string
}

// Notifier envía eventos a Telegram, Discord, ntfy, webhook...
type Notifier interface {
	Name() string
	Send(ctx context.Context, e Event) error
}

// Fetcher hace peticiones HTTP con niveles: plano → huella de navegador → trawl.
type Fetcher interface {
	Do(ctx context.Context, req *http.Request) (*http.Response, error)
}
