package core

import (
	"context"
	"net/http"
	"time"
)

// Query is an active search (backlog, upgrade or manual).
type Query struct {
	Kind    MediaKind
	Text    string
	Year    int
	Season  int
	Episode int
	IDs     map[string]string // tmdb, imdb, tvdb, mbid, isbn
	// Platform narrows a game search to one platform slug (internal/media/platform); "" = any.
	Platform string
	// Language asks for the titles in this language too (TMDB code, e.g. es-ES; "" = the
	// provider's default): providers that can put them in Extra["local_title"] and
	// Extra["local_language"], keeping Title as the provider's default title.
	Language string
}

// Source is a source of items: Torznab, RSS, Telegram...
type Source interface {
	Name() string
	// Poll returns what is new since the stored cursor.
	Poll(ctx context.Context, cursor string) (items []Item, next string, err error)
	// Search runs an active search (may be unsupported: return ErrUnsupported).
	Search(ctx context.Context, q Query) ([]Item, error)
}

// Backfiller is a Source that can read the content it already had before it was added,
// page by page ("Load all"). The token is opaque to the caller: "" starts from the
// beginning, and a returned "" means the end was reached.
type Backfiller interface {
	Backfill(ctx context.Context, token string) (items []Item, next string, err error)
}

// IndexRepo is the access to index.db.
type IndexRepo interface {
	Upsert(ctx context.Context, items []Item) error
	Find(ctx context.Context, q Query) ([]Item, error)
	Cursor(ctx context.Context, sourceID int64) (string, error)
	SetCursor(ctx context.Context, sourceID int64, cursor string) error
}

// Parser turns release titles into Parsed. One per media kind.
type Parser interface {
	Parse(title string) (Parsed, bool)
}

// Decider picks the best release for a Wanted.
type Decider interface {
	Pick(w Wanted, candidates []Release) (*Release, []Rejection)
}

// Progress is the state of a download inside the client.
type Progress struct {
	Done    bool
	Failed  bool
	Percent float64
	Path    string // where the finished download lives (file or folder)
	Message string
	// Seeding goals reached (torrents): the client may be told to remove it.
	SeedDone bool
	// Seeding is how long it has seeded (torrents; 0 = unknown or not seeding yet).
	Seeding time.Duration
	// Waiting: the client holds the download on purpose (queued behind others, or retrying
	// after a network or disk error) and says why in Message. It is not stalled.
	Waiting bool
}

// Downloader sends and tracks downloads. Chosen by the SourceRef scheme.
type Downloader interface {
	Name() string
	Handles(ref SourceRef) bool
	Add(ctx context.Context, r Release) (clientRef string, err error)
	Status(ctx context.Context, clientRef string) (Progress, error)
	Remove(ctx context.Context, clientRef string, deleteData bool) error
}

// ImportMover is implemented by download clients whose finished downloads nothing else needs
// (no seeding): arrgo deletes them once imported, so the file ends up moved into the library
// instead of left behind in the downloads folder.
type ImportMover interface {
	MoveOnImport() bool
}

// Step is one post-processing step (verify, unpack, import, notify, cleanup).
type Step interface {
	Name() string
	Run(ctx context.Context, j *Job) error
}

// MetadataProvider resolves entities (TMDB, MusicBrainz, Open Library...).
// Resolution order: local meta-*.db → cache.db → live API.
type MetadataProvider interface {
	Name() string
	Kinds() []MediaKind
	Lookup(ctx context.Context, q Query) ([]Entity, error)
	Get(ctx context.Context, kind MediaKind, providerID string) (*Entity, error)
}

// IDKeyer is a MetadataProvider whose ids live under their own key in Entity.IDs (tvmaze,
// anilist, discogs...). metadata.Chain sends it only ids written "<key>:<id>", so its numeric
// ids are never confused with TMDB's.
type IDKeyer interface {
	IDKey() string
}

// Enricher adds to an entity resolved by another provider: artwork, ratings, genres, ids.
// It only fills what is missing and returns nil when it has nothing to look the entity up by.
type Enricher interface {
	Name() string
	Kinds() []MediaKind
	Enrich(ctx context.Context, e *Entity) error
}

// Entity is a movie, series, episode, album or book in the library.
type Entity struct {
	ID        int64
	Kind      MediaKind
	ParentID  int64 // episode → series
	Title     string
	Year      int
	Season    int
	Episode   int
	Overview  string
	IDs       map[string]string // tmdb, imdb, tvdb, mbid, isbn
	ImageRefs map[string]string // poster, fanart: references only
	Extra     map[string]string // kind specific: artist, author, air_date, series_type, monitor...
	Monitored bool
	ProfileID int64
	RootID    int64
	Path      string // folder inside the root folder, relative
	AddedAt   time.Time
	Children  []Entity // seasons/episodes returned by metadata providers
}

// MediaServer tells Plex, Jellyfin, Emby or Kodi about new or changed paths.
type MediaServer interface {
	Name() string
	Notify(ctx context.Context, paths []string) error
}

// Event types sent to notifiers.
const (
	EventGrab    = "grab"
	EventImport  = "import"
	EventUpgrade = "upgrade"
	EventFailure = "failure"
	EventHealth  = "health"
	EventRequest = "request"
	EventTest    = "test"
)

// Event is what gets notified (grab, import, upgrade, failure, health).
type Event struct {
	Type    string
	Title   string
	Message string
}

// Notifier sends events to Telegram, Discord, ntfy, webhook...
type Notifier interface {
	Name() string
	Send(ctx context.Context, e Event) error
}

// Fetcher does HTTP requests in tiers: plain → browser fingerprint → trawl.
type Fetcher interface {
	Do(ctx context.Context, req *http.Request) (*http.Response, error)
}

// Placement maps a downloaded file to its destination inside a root folder.
type Placement struct {
	Src      string // absolute path of the downloaded (or unpacked) file
	EntityID int64
	Rel      string // destination relative to the root folder
	Quality  string
}

// MediaHandler is what the core needs from a media kind plugin (movies, TV, music, books).
// The core only talks to kinds through this interface.
type MediaHandler interface {
	Kind() MediaKind
	Parser
	// Scale is the default quality scale of the kind, lowest first.
	Scale() []string
	// Titles returns the normalised titles a release may use for the entity.
	Titles(e Entity, parent *Entity) []string
	// Match reports whether a parsed release is for target (parent is the series of an episode).
	Match(target Entity, parent *Entity, p Parsed) bool
	// Query builds the active search for target.
	Query(target Entity, parent *Entity) Query
	// Folder is the folder of a new top-level entity inside its root folder.
	Folder(e Entity) string
	// MediaFile reports whether a downloaded file belongs to this kind.
	MediaFile(name string, size int64) bool
	// Plan places downloaded files. target is what was grabbed; siblings are the other
	// entities a pack may contain (episodes of the same series).
	Plan(target Entity, parent *Entity, siblings []Entity, files []string, quality string) ([]Placement, error)
}

// PathParser is implemented by media handlers that recognise files already inside a root
// folder: the top-level title and year come from the folder, the quality and the child
// (season/episode, track) from the file.
type PathParser interface {
	ParsePath(rel string) (Parsed, bool)
}

// PathMatcher is implemented by media handlers whose folders follow a pattern the
// administrator chose: it reads a library file by that pattern. folder is the item's folder;
// key tells apart the items that share it (a "2021" folder holding every movie of 2021).
// ok is false when the file does not follow the pattern (or the pattern is the default).
type PathMatcher interface {
	MatchPath(rel string) (p Parsed, folder, key string, ok bool)
}

// ArchiveKeeper is implemented by kinds for which some archive formats are the media itself
// (a game's .iso disc image or .zip ROM): those files are imported as they are, not unpacked.
type ArchiveKeeper interface {
	KeepArchive(name string) bool
}

// FolderDepther is implemented by kinds whose item folder is more than one level deep
// inside the root folder ("Artist/Album (Year)" is 2).
type FolderDepther interface {
	FolderDepth() int
}

// FolderDepth returns how many path components name an item folder for a handler.
func FolderDepth(h MediaHandler) int {
	if d, ok := h.(FolderDepther); ok && d.FolderDepth() > 0 {
		return d.FolderDepth()
	}
	return 1
}
