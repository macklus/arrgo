package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/engine"
	"github.com/macklus/arrgo/internal/indexer"
	"github.com/macklus/arrgo/internal/indexer/indexpack"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/kit/health"
	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/platform"
	"github.com/macklus/arrgo/internal/registry"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
	"github.com/macklus/arrgo/internal/web/views"
)

// Backend groups the services the web drives. Any of them may be nil in tests.
type Backend struct {
	Engine   *engine.Engine
	Indexer  *indexer.Manager
	Registry *registry.Registry
	Meta     *catalog.Chain
	Kinds    media.Registry
	Index    store.Index
	// MetadataFor reports whether titles of a kind can be looked up (catalogs, keys, live providers).
	MetadataFor   func(k core.MediaKind) bool
	TMDBKeySource func() string // settings | config | builtin | "" (none)
	Catalogs      CatalogService
	Backup        func(ctx context.Context) (string, error)
	Scanner       Scanner
	// Load says when the background work is paused because the machine is busy (nil = never).
	Load      *load.Guard
	Health    HealthChecker
	BackupDir string
	Telegram  *telegram.Accounts
	Announce  func(ctx context.Context, e core.Event)
	Packs     *indexpack.Service
	MetaPacks func(ctx context.Context) *views.MetaPackInfo
	SyncFeeds func(ctx context.Context) (int, error)
	SyncLists func(ctx context.Context) (int, error)
	// ParseRulesChanged reloads the name parser rules after an edit.
	ParseRulesChanged func(ctx context.Context) error
	// AfterSetup scans the library folders chosen at setup (and renames them to the library
	// language when that is forced for existing items).
	AfterSetup func(ctx context.Context)
	// LocalTitle is the title of a TMDB movie or series in the library language ("" = no
	// translation), from TMDB's translations (cached a week).
	LocalTitle func(ctx context.Context, kind core.MediaKind, tmdbID string) (string, error)
	// ApplyLanguage names the existing library in the library language (runs in the background).
	ApplyLanguage func(ctx context.Context)
	// DebugOff indexes again from scratch the catalogs the debug mode cut (runs in the background).
	DebugOff func(ctx context.Context)
	// RefreshCalendar asks the providers again for the dates shown between from and to (in the
	// background; false when a refresh already runs); CalendarProgress reports the running one.
	RefreshCalendar  func(ctx context.Context, from, to time.Time, label string) bool
	CalendarProgress func() (label string, done, total int, running bool)
}

// HealthChecker is what the web needs from the health checks.
type HealthChecker interface {
	Run(ctx context.Context) []health.Check
	Last() ([]health.Check, time.Time)
	Problems() []health.Check
}

// kindPaths maps media kinds to their URL segment.
var kindPaths = map[core.MediaKind]string{core.KindMovie: "movies", core.KindTV: "tv", core.KindMusic: "music", core.KindBook: "books", core.KindGame: "games"}

func kindTitle(k core.MediaKind) string {
	return map[core.MediaKind]string{core.KindMovie: "Movies", core.KindTV: "TV", core.KindMusic: "Music", core.KindBook: "Books", core.KindGame: "Games"}[k]
}

func (s *Server) libraryRoutes(viewer, user, admin *echo.Group) {
	for kind, seg := range kindPaths {
		k := kind
		base := "/" + seg
		viewer.GET(base, func(c *echo.Context) error { return s.libraryList(c, k) })
		viewer.GET(base+"/:id", func(c *echo.Context) error { return s.libraryDetail(c, k) })
		user.GET(base+"/:id/releases", func(c *echo.Context) error { return s.releases(c, k) })
		user.POST(base+"/:id/search", func(c *echo.Context) error { return s.searchNow(c, k) })
		admin.GET(base+"/add", func(c *echo.Context) error { return s.addForm(c, k) })
		admin.POST(base+"/add", func(c *echo.Context) error { return s.addSubmit(c, k) })
		admin.POST(base+"/:id/grab", func(c *echo.Context) error { return s.grab(c, k) })
		admin.POST(base+"/:id/edit", func(c *echo.Context) error { return s.editEntity(c, k) })
		admin.POST(base+"/:id/monitor", func(c *echo.Context) error { return s.toggleMonitor(c, k) })
		admin.POST(base+"/:id/delete", func(c *echo.Context) error { return s.deleteEntity(c, k) })
	}
}

func entityURL(e core.Entity) string {
	return fmt.Sprintf("/%s/%d", kindPaths[e.Kind], e.ID)
}

// available reports whether the kind has a plugin in this build.
func (s *Server) available(k core.MediaKind) bool {
	if s.B == nil || s.B.Kinds == nil {
		return false
	}
	_, ok := s.B.Kinds[k]
	return ok
}

func (s *Server) libraryList(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	p := s.settingsPage(c, kindTitle(k))
	if !s.available(k) {
		return render(c, http.StatusOK, views.NotYet(p, kindTitle(k)))
	}
	filter := c.QueryParam("filter")
	ents, err := s.App.Entities(ctx, store.EntityFilter{Kind: k, ParentID: -1, Search: c.QueryParam("q")})
	if err != nil {
		return err
	}
	rows := make([]views.EntityRow, 0, len(ents))
	for _, e := range ents {
		r := s.entityRow(ctx, e)
		switch filter {
		case "missing":
			if r.HasFile {
				continue
			}
		case "have":
			if !r.HasFile {
				continue
			}
		case "unmonitored":
			if e.Monitored {
				continue
			}
		case "tag":
			if !hasTag(e.Extra["tags"], c.QueryParam("tag")) {
				continue
			}
		case "upgradable":
			if !r.HasFile || !s.upgradable(ctx, e) {
				continue
			}
		}
		rows = append(rows, r)
	}
	if t := strings.TrimSpace(c.QueryParam("tag")); t != "" && filter != "tag" {
		kept := rows[:0]
		for _, r := range rows {
			if hasTag(r.Entity.Extra["tags"], t) {
				kept = append(kept, r)
			}
		}
		rows = kept
	}
	p.Sub = fmt.Sprintf("%d shown", len(rows))
	lf := views.LibraryFilter{Query: c.QueryParam("q"), Filter: filter, Tag: c.QueryParam("tag"), List: c.QueryParam("view") == "list",
		Back: c.Request().URL.RequestURI()}
	return render(c, http.StatusOK, views.Library(p, string(k), kindPaths[k], rows, lf))
}

func (s *Server) entityRow(ctx context.Context, e core.Entity) views.EntityRow {
	r := views.EntityRow{Entity: e, URL: entityURL(e)}
	if e.Kind == core.KindTV {
		mon := true
		eps, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: e.ID, Monitored: &mon})
		have := 0
		for _, ep := range eps {
			if s.App.HasFile(ctx, ep.ID) {
				have++
			}
		}
		r.HasFile = len(eps) > 0 && have == len(eps)
		r.Status = fmt.Sprintf("%d of %d episodes", have, len(eps))
	} else {
		r.HasFile = s.App.HasFile(ctx, e.ID)
		r.Quality = s.App.BestQuality(ctx, e.ID)
		switch {
		case r.HasFile:
			r.Status = "downloaded"
		case !e.Monitored:
			r.Status = "unmonitored"
		default:
			r.Status = "missing"
		}
	}
	if j, err := s.App.ActiveJob(ctx, e.ID); err == nil && j.State != core.StateWanted {
		r.Status = string(j.State)
	}
	return r
}

func (s *Server) loadEntity(c *echo.Context, k core.MediaKind) (core.Entity, error) {
	e, err := s.App.Entity(c.Request().Context(), paramInt(c, "id"))
	if err != nil {
		return e, err
	}
	if e.Kind != k || e.ParentID != 0 {
		return e, core.ErrNotFound
	}
	return e, nil
}

func (s *Server) libraryDetail(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	d := views.EntityDetail{Row: s.entityRow(ctx, e), KindPath: kindPaths[k]}
	d.Files, _ = s.App.FilesForEntity(ctx, e.ID)
	d.History, _ = s.App.History(ctx, e.ID, 50, 0)
	d.Jobs, _ = s.App.JobsForEntity(ctx, e.ID)
	d.Profiles, _ = s.App.Profiles(ctx)
	if e.Kind == core.KindTV {
		d.Children, _ = s.App.Entities(ctx, store.EntityFilter{ParentID: e.ID})
		d.ChildHas = map[int64]string{}
		for _, ch := range d.Children {
			if s.App.HasFile(ctx, ch.ID) {
				d.ChildHas[ch.ID] = s.App.BestQuality(ctx, ch.ID)
				if d.ChildHas[ch.ID] == "" {
					d.ChildHas[ch.ID] = "yes"
				}
			}
		}
	}
	if root, err := s.App.RootFolder(ctx, e.RootID); err == nil {
		d.Folder = filepath.Join(root.Path, e.Path)
	}
	return render(c, http.StatusOK, views.Detail(s.settingsPage(c, views.EntityTitle(e)), d))
}

func (s *Server) addForm(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	p := s.settingsPage(c, "Add "+strings.ToLower(kindTitle(k)))
	if !s.available(k) {
		return render(c, http.StatusOK, views.NotYet(p, kindTitle(k)))
	}
	f := views.AddForm{Kind: string(k), KindPath: kindPaths[k], Query: strings.TrimSpace(c.QueryParam("q"))}
	if pl, ok := platform.BySlug(c.QueryParam("platform")); ok && k == core.KindGame {
		f.Platform = pl.Slug
	}
	f.Roots, _ = s.App.RootFolders(ctx, k)
	f.Profiles, _ = s.App.Profiles(ctx)
	f.MetaAvailable = s.metadataFor(k)
	if f.Query != "" && f.MetaAvailable {
		res, err := s.lookupContent(ctx, core.Query{Kind: k, Text: f.Query, Platform: f.Platform})
		if err != nil && !errors.Is(err, catalog.ErrNotConfigured) {
			f.Error = "Lookup failed: " + err.Error()
		}
		h, _ := s.B.Kinds.Get(k) // the folder arrgo would give each result (its naming)
		for _, r := range res {
			row := views.LookupRow{Entity: r}
			if h != nil {
				e := r
				e.Kind = k
				row.Named = h.Folder(e)
			}
			for prov, id := range r.IDs {
				if existing, err := s.App.EntityByProviderID(ctx, k, prov, id); err == nil {
					row.ExistingURL = entityURL(existing)
					break
				}
			}
			row.Key = lookupKey(r)
			f.Results = append(f.Results, row)
		}
		// Coming from the header search with one result chosen: show only that one.
		if key := c.QueryParam("key"); key != "" {
			for _, r := range f.Results {
				if r.Key == key {
					f.Results = []views.LookupRow{r}
					break
				}
			}
		}
	}
	return render(c, http.StatusOK, views.Add(p, f))
}

func yearSuffix(q string) int {
	if len(q) < 6 || q[len(q)-5] != ' ' {
		return 0
	}
	y, err := strconv.Atoi(q[len(q)-4:])
	if err != nil || y < 1880 || y > 2100 {
		return 0
	}
	return y
}

// lookupKey is the provider id used to add a lookup result: "tmdb:438631", "tvmaze:82".
func lookupKey(e core.Entity) string { return catalog.Key(e) }

func (s *Server) addSubmit(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	ent, err := s.entityFromForm(ctx, c, k)
	if err != nil {
		return s.redirect(c, "/"+kindPaths[k]+"/add", err.Error())
	}
	search := formBool(c, "search")
	existing := ent.Path != "" && s.B.Scanner != nil // its folder was chosen: it may hold it already
	id, err := s.B.Engine.Add(ctx, ent, search && !existing)
	if err != nil {
		return s.redirect(c, "/"+kindPaths[k]+"/add", "Cannot add: "+err.Error())
	}
	s.Log.Info("added", "kind", k, "title", ent.Title, "entity_id", id, "folder", ent.Path, "by", currentUser(c).Username)
	msg := views.EntityTitle(ent) + " added."
	if existing {
		// Its folder is scanned first, so a search only looks for what is not there.
		root, _ := s.App.RootFolder(ctx, ent.RootID)
		bg := context.WithoutCancel(ctx)
		go func() {
			if _, err := s.B.Scanner.ScanRoot(bg, root, ent.Path); err != nil {
				s.Log.Warn("folder of an added item not scanned", "path", ent.Path, "err", err)
			}
			if search {
				if err := s.B.Engine.SearchEntity(bg, id, true); err != nil {
					s.Log.Warn("search after the scan", "entity_id", id, "err", err)
				}
			}
		}()
		msg = views.EntityTitle(ent) + " added: its folder " + ent.Path + " is being scanned" + ifText(search, ", then what is missing is searched.", ".")
	}
	return s.redirect(c, fmt.Sprintf("/%s/%d", kindPaths[k], id), msg)
}

// lookupEntity loads a title from the content databases by its provider key ("tmdb:603"),
// refusing what is already in the library.
func (s *Server) lookupEntity(ctx context.Context, k core.MediaKind, key string) (core.Entity, error) {
	prov, id, ok := strings.Cut(key, ":")
	if !ok {
		return core.Entity{}, errors.New("bad provider id")
	}
	if existing, err := s.App.EntityByProviderID(ctx, k, prov, id); err == nil {
		return core.Entity{}, fmt.Errorf("%s is already in the library", views.EntityTitle(existing))
	}
	if s.B.Meta == nil {
		return core.Entity{}, errors.New("no metadata provider")
	}
	got, err := s.B.Meta.Get(ctx, k, catalog.GetID(key))
	if err != nil {
		return core.Entity{}, fmt.Errorf("cannot load %s: %w", key, err)
	}
	got.Kind = k
	return *got, nil
}

// entityFromForm resolves the provider id (or manual fields) into a full entity.
func (s *Server) entityFromForm(ctx context.Context, c *echo.Context, k core.MediaKind) (core.Entity, error) {
	var ent core.Entity
	if key := strings.TrimSpace(c.FormValue("key")); key != "" {
		var err error
		if ent, err = s.lookupEntity(ctx, k, key); err != nil {
			return ent, err
		}
	} else {
		ent = core.Entity{Kind: k, Title: strings.TrimSpace(c.FormValue("title")), Year: int(formInt(c, "year")),
			IDs: map[string]string{}, Extra: map[string]string{}}
		if ent.Title == "" {
			return ent, errors.New("a title is required")
		}
		for _, f := range []string{"tmdb", "imdb", "tvdb", "mbid", "isbn"} {
			if v := strings.TrimSpace(c.FormValue(f)); v != "" {
				ent.IDs[f] = v
			}
		}
		for _, f := range []string{"artist", "author"} {
			if v := strings.TrimSpace(c.FormValue(f)); v != "" {
				ent.Extra[f] = v
			}
		}
	}
	ent.Kind = k
	if k == core.KindGame {
		if ent.Extra == nil {
			ent.Extra = map[string]string{}
		}
		if pl, ok := platform.BySlug(c.FormValue("platform")); ok {
			ent.Extra["platform"] = pl.Slug
		}
		if ent.Extra["platform"] == "" {
			return ent, errors.New("choose the game's platform")
		}
	}
	ent.Monitored = formBool(c, "monitored")
	ent.RootID = formInt(c, "root_id")
	ent.ProfileID = formInt(c, "profile_id")
	if ent.Extra == nil {
		ent.Extra = map[string]string{}
	}
	if v := c.FormValue("min_availability"); v != "" {
		ent.Extra["min_availability"] = v
	}
	if v := c.FormValue("series_type"); v != "" {
		ent.Extra["series_type"] = v
	}
	if v := c.FormValue("monitor"); v != "" {
		ent.Extra["monitor"] = v
		applyMonitorOption(&ent, v)
	}
	if ent.RootID == 0 {
		roots, _ := s.App.RootFolders(ctx, k)
		if len(roots) == 0 {
			return ent, fmt.Errorf("add a root folder for %s first", k)
		}
		ent.RootID = roots[0].ID
	}
	// Its folder chosen in the root folder (already downloaded): kept as it is.
	if p := strings.TrimSpace(c.FormValue("path")); p != "" {
		root, err := s.App.RootFolder(ctx, ent.RootID)
		if err != nil {
			return ent, err
		}
		rel, ok := insideRoot(root.Path, p)
		if !ok || rel == "" {
			return ent, errors.New("the folder must be inside the root folder " + root.Path)
		}
		if !isDir(filepath.Join(root.Path, rel)) {
			return ent, fmt.Errorf("there is no folder %s in %s", rel, root.Path)
		}
		ent.Path = rel
	}
	return ent, nil
}

func hasTag(tags, want string) bool {
	for _, t := range strings.Split(tags, ",") {
		if strings.EqualFold(strings.TrimSpace(t), strings.TrimSpace(want)) && want != "" {
			return true
		}
	}
	return false
}

// applyMonitorOption marks which episodes of a new series are monitored:
// all, future, missing, first_season, last_season, none.
func applyMonitorOption(e *core.Entity, opt string) {
	last := 0
	for _, ch := range e.Children {
		if ch.Season > last {
			last = ch.Season
		}
	}
	for i := range e.Children {
		ch := &e.Children[i]
		switch opt {
		case "future":
			ch.Monitored = ch.Extra["air_date"] == "" || !engine.Available(*ch, e, nowFunc())
		case "first_season":
			ch.Monitored = ch.Season == 1
		case "last_season":
			ch.Monitored = ch.Season == last
		case "none":
			ch.Monitored = false
		default: // all, missing
			ch.Monitored = ch.Season > 0
		}
	}
}

func (s *Server) searchNow(c *echo.Context, k core.MediaKind) error {
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	if err := s.B.Engine.SearchEntity(c.Request().Context(), e.ID, true); err != nil {
		return s.redirect(c, entityURL(e), "Search finished with errors: "+err.Error())
	}
	return s.redirect(c, entityURL(e), "Search finished.")
}

func (s *Server) releases(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.App.Entity(ctx, paramInt(c, "id"))
	if err != nil || e.Kind != k {
		return core.ErrNotFound
	}
	res, err := s.B.Engine.Candidates(ctx, e.ID, c.QueryParam("active") == "1")
	if err != nil {
		return err
	}
	back := entityURL(e)
	if e.ParentID > 0 {
		back = fmt.Sprintf("/%s/%d", kindPaths[k], e.ParentID)
	}
	return render(c, http.StatusOK, views.Releases(s.settingsPage(c, "Releases for "+views.EntityTitle(e)), e, back,
		kindPaths[k], res.Ranked, res.Rejections, !res.WaitUntil.IsZero(), auth.Role(currentUser(c).Role).Can(auth.RoleAdmin)))
}

func (s *Server) grab(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.App.Entity(ctx, paramInt(c, "id"))
	if err != nil || e.Kind != k {
		return core.ErrNotFound
	}
	back := entityURL(e)
	if e.ParentID > 0 {
		back = fmt.Sprintf("/%s/%d", kindPaths[k], e.ParentID)
	}
	if err := s.B.Engine.GrabItem(ctx, e.ID, formInt(c, "item_id")); err != nil {
		return s.redirect(c, back, "Grab failed: "+err.Error())
	}
	return s.redirect(c, back, "Sent to the download client.")
}

func (s *Server) editEntity(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	e.Monitored = formBool(c, "monitored")
	if pid := formInt(c, "profile_id"); pid > 0 {
		e.ProfileID = pid
	}
	for _, f := range []string{"min_availability", "series_type", "tags"} {
		if v, ok := c.FormValues(); ok == nil && v.Has(f) {
			e.Extra[f] = strings.TrimSpace(c.FormValue(f))
		}
	}
	if _, err := s.App.SaveEntity(ctx, e); err != nil {
		return err
	}
	if e.Monitored {
		_ = s.B.Engine.EnsureJobs(ctx, e.ID)
	}
	return s.redirect(c, entityURL(e), "Saved.")
}

// toggleMonitor flips the monitored flag from the library grid and goes back to it.
func (s *Server) toggleMonitor(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	e.Monitored = !e.Monitored
	if _, err := s.App.SaveEntity(ctx, e); err != nil {
		return err
	}
	msg := views.EntityTitle(e) + " is no longer monitored."
	if e.Monitored {
		msg = views.EntityTitle(e) + " is monitored."
		if s.B != nil && s.B.Engine != nil {
			_ = s.B.Engine.EnsureJobs(ctx, e.ID)
		}
	}
	back := c.FormValue("back")
	if !strings.HasPrefix(back, "/"+kindPaths[k]) {
		back = "/" + kindPaths[k]
	}
	return s.redirect(c, back, msg)
}

func (s *Server) deleteEntity(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	if formBool(c, "delete_files") {
		files, _ := s.App.FilesForEntity(ctx, e.ID)
		for _, f := range files {
			if root, err := s.App.RootFolder(ctx, f.RootID); err == nil {
				_ = s.B.Engine.Recycle(filepath.Join(root.Path, f.RelPath))
			}
			_ = s.App.DeleteFile(ctx, f.ID)
		}
	}
	if formBool(c, "exclude") {
		if key := lookupKey(e); key != "" {
			_ = s.App.Exclude(ctx, e.Kind, key, views.EntityTitle(e))
		}
	}
	jobs, _ := s.App.JobsForEntity(ctx, e.ID)
	for _, j := range jobs {
		_ = s.B.Engine.Cancel(ctx, j.ID, false)
	}
	if err := s.App.DeleteEntity(ctx, e.ID); err != nil {
		return err
	}
	_ = s.App.AddHistory(ctx, 0, "deleted", views.EntityTitle(e), map[string]string{"by": currentUser(c).Username})
	return s.redirect(c, "/"+kindPaths[k], views.EntityTitle(e)+" deleted.")
}
