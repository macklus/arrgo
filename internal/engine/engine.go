// Package engine drives the download workflow of DESIGN section 4: find candidates in the
// local index (plus active searches), decide, grab through the download router, track the
// download, post-process (verify → unpack → import) and notify. A failure in any phase
// blocklists the release and goes back to searching with the next candidate.
package engine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/search/decide"
	"github.com/macklus/arrgo/internal/search/quality"
	"github.com/macklus/arrgo/internal/store"
)

// Searcher runs active searches on the sources (the indexer manager).
type Searcher interface {
	Search(ctx context.Context, q core.Query) ([]store.IndexedItem, error)
}

// Announcer sends events to the configured notifiers (Telegram, Discord...).
type Announcer interface {
	Announce(ctx context.Context, e core.Event)
}

// MediaQueue receives imported paths for the media servers.
type MediaQueue interface {
	Queue(paths ...string)
}

// Unpacker extracts archives found in a download. It returns the extracted files and a
// cleanup function that removes them after the import.
type Unpacker interface {
	Unpack(ctx context.Context, jobID int64, archives []string) (files []string, cleanup func(), err error)
}

// Prober reads the real quality of an imported video file (ffprobe) given the claimed one.
type Prober interface {
	Probe(ctx context.Context, path, claimed string) (summary string, realQuality string, err error)
}

// Engine is the workflow orchestrator.
type Engine struct {
	// NameNew may set Extra["name_title"] on items being added (library language).
	NameNew  func(e *core.Entity)
	App      store.App
	Index    store.Index
	Kinds    media.Registry
	Search   Searcher
	Router   func() *download.Router
	Media    MediaQueue
	Announce Announcer
	Unpack   Unpacker
	Probe    Prober
	Meta     MetaGetter // refreshes series episodes (nil = no refresh)
	Events   *events.Hub
	Log      *slog.Logger

	DataDir      string        // /data, for the recycle bin and temporary files
	StalledAfter time.Duration // no progress for this long → failed
	// RemoveAfterSeeding reports whether torrents are removed from the client once their
	// seeding goals are met (nil = never).
	RemoveAfterSeeding func() bool
	// WriteNFO reports whether Kodi .nfo files are written on import (nil = never).
	WriteNFO func() bool
	// Language is the library language ("es-ES"; "" = none): releases in it come first when
	// the profile names no language of its own.
	Language func() string
	Now      func() time.Time

	mu   sync.Mutex
	busy map[int64]bool
	wake chan struct{}
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) announce(ctx context.Context, typ, title, msg string) {
	if e.Announce != nil {
		e.Announce.Announce(ctx, core.Event{Type: typ, Title: title, Message: msg})
	}
}

func (e *Engine) publish(j *store.JobRow, title string) {
	e.Events.Publish(events.TopicQueue, map[string]any{"job_id": j.ID, "entity_id": j.EntityID, "state": j.State,
		"progress": j.Progress, "title": title})
}

// claim marks a job as being processed; false if someone else has it.
func (e *Engine) claim(id int64) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.busy == nil {
		e.busy = map[int64]bool{}
	}
	if e.busy[id] {
		return false
	}
	e.busy[id] = true
	return true
}

func (e *Engine) release(id int64) {
	e.mu.Lock()
	delete(e.busy, id)
	e.mu.Unlock()
}

// target bundles an entity with what is needed to work on it.
type target struct {
	ent     core.Entity
	parent  *core.Entity
	handler core.MediaHandler
	profile quality.Profile
	root    store.RootFolder
}

func (t target) label() string {
	if t.parent != nil {
		if t.ent.Season > 0 || t.ent.Episode > 0 {
			return fmt.Sprintf("%s S%02dE%02d", t.parent.Title, t.ent.Season, t.ent.Episode)
		}
		return t.parent.Title + " - " + t.ent.Title
	}
	if t.ent.Year > 0 {
		return fmt.Sprintf("%s (%d)", t.ent.Title, t.ent.Year)
	}
	return t.ent.Title
}

func (e *Engine) load(ctx context.Context, entityID int64) (target, error) {
	var t target
	ent, err := e.App.Entity(ctx, entityID)
	if err != nil {
		return t, err
	}
	t.ent = ent
	top := ent
	if ent.ParentID > 0 {
		p, err := e.App.Entity(ctx, ent.ParentID)
		if err != nil {
			return t, fmt.Errorf("parent of %d: %w", entityID, err)
		}
		t.parent = &p
		top = p
	}
	if t.handler, err = e.Kinds.Get(ent.Kind); err != nil {
		return t, err
	}
	if top.RootID > 0 {
		t.root, err = e.App.RootFolder(ctx, top.RootID)
	} else {
		var roots []store.RootFolder
		roots, err = e.App.RootFolders(ctx, ent.Kind)
		if err == nil && len(roots) == 0 {
			err = fmt.Errorf("no root folder for %s", ent.Kind)
		}
		if err == nil {
			t.root = roots[0]
		}
	}
	if err != nil {
		return t, err
	}
	pid := top.ProfileID
	if pid == 0 {
		pid = t.root.ProfileID
	}
	if pid == 0 {
		return t, fmt.Errorf("%s has no quality profile", t.label())
	}
	p, err := e.App.Profile(ctx, pid)
	if err != nil {
		return t, fmt.Errorf("profile %d: %w", pid, err)
	}
	t.profile = p.Profile
	return t, nil
}

// Add stores a new top-level entity (and its children), creates its job and, when
// search is true, searches for it in the background.
func (e *Engine) Add(ctx context.Context, ent core.Entity, search bool) (int64, error) {
	h, err := e.Kinds.Get(ent.Kind)
	if err != nil {
		return 0, err
	}
	for prov, pid := range ent.IDs {
		if pid == "" {
			continue
		}
		if existing, err := e.App.EntityByProviderID(ctx, ent.Kind, prov, pid); err == nil {
			return existing.ID, fmt.Errorf("%s is already in the library", existing.Title)
		}
	}
	if e.NameNew != nil {
		if ent.Extra == nil {
			ent.Extra = map[string]string{}
		}
		e.NameNew(&ent)
	}
	if ent.Path == "" {
		ent.Path = h.Folder(ent)
	}
	id, err := e.App.SaveEntity(ctx, ent)
	if err != nil {
		return 0, err
	}
	for _, c := range ent.Children {
		c.Kind, c.ParentID, c.ProfileID, c.RootID = ent.Kind, id, 0, 0
		if _, err := e.App.SaveEntity(ctx, c); err != nil {
			return id, err
		}
	}
	_ = e.App.AddHistory(ctx, id, "added", ent.Title, nil)
	e.Events.Publish(events.TopicLibrary, map[string]any{"entity_id": id, "action": "added"})
	if err := e.EnsureJobs(ctx, id); err != nil {
		return id, err
	}
	if search && ent.Monitored {
		go func() {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			if err := e.SearchEntity(sctx, id, true); err != nil {
				e.Log.Warn("search on add failed", "entity_id", id, "err", err)
			}
		}()
	}
	return id, nil
}

// wantedTargets returns the entities that can be downloaded for a top-level entity:
// the entity itself, or its monitored children (episodes) when it has any.
func (e *Engine) wantedTargets(ctx context.Context, id int64) ([]core.Entity, error) {
	ent, err := e.App.Entity(ctx, id)
	if err != nil {
		return nil, err
	}
	if ent.ParentID > 0 || ent.Kind != core.KindTV {
		return []core.Entity{ent}, nil
	}
	mon := true
	return e.App.Entities(ctx, store.EntityFilter{ParentID: id, Monitored: &mon})
}

// NeedsDownload reports whether a monitored entity lacks a file or is below the cutoff.
func (e *Engine) NeedsDownload(ctx context.Context, t target) bool {
	if !t.ent.Monitored || (t.parent != nil && !t.parent.Monitored) {
		return false
	}
	if !Available(t.ent, t.parent, e.now()) {
		return false
	}
	have := e.App.BestQuality(ctx, t.ent.ID)
	if !e.App.HasFile(ctx, t.ent.ID) {
		return true
	}
	return t.profile.Upgrades && have != "" && !t.profile.CutoffMet(have)
}

// Available reports whether an entity can already be downloaded: episodes and movies with a
// future air/release date are not searched yet. Movies may require a minimum availability.
func Available(ent core.Entity, parent *core.Entity, now time.Time) bool {
	date := ent.Extra["air_date"]
	if ent.Kind == core.KindMovie {
		switch ent.Extra["min_availability"] {
		case "released":
			date = firstNonEmpty(ent.Extra["digital_release"], ent.Extra["release_date"])
		case "in_cinemas", "":
			date = ent.Extra["release_date"]
		case "announced":
			date = ""
		}
	}
	if date == "" {
		return true
	}
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return true
	}
	return !t.After(now)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// EnsureJobs creates wanted jobs for the targets of a top-level entity that need a download.
func (e *Engine) EnsureJobs(ctx context.Context, id int64) error {
	targets, err := e.wantedTargets(ctx, id)
	if err != nil {
		return err
	}
	for _, ent := range targets {
		t, err := e.load(ctx, ent.ID)
		if err != nil {
			return err
		}
		if !e.NeedsDownload(ctx, t) {
			continue
		}
		if _, err := e.App.CreateJob(ctx, ent.ID, ent.Kind); err != nil {
			return err
		}
	}
	return nil
}

// SearchEntity searches every target of an entity (episodes of a series) now.
func (e *Engine) SearchEntity(ctx context.Context, id int64, active bool) error {
	if err := e.EnsureJobs(ctx, id); err != nil {
		return err
	}
	targets, err := e.wantedTargets(ctx, id)
	if err != nil {
		return err
	}
	return e.searchTargets(ctx, targets, active)
}

// SearchSeason searches the wanted episodes of one season of a series.
func (e *Engine) SearchSeason(ctx context.Context, seriesID int64, season int, active bool) error {
	if err := e.EnsureJobs(ctx, seriesID); err != nil {
		return err
	}
	mon := true
	eps, err := e.App.Entities(ctx, store.EntityFilter{ParentID: seriesID, Season: season, Monitored: &mon})
	if err != nil {
		return err
	}
	return e.searchTargets(ctx, eps, active)
}

func (e *Engine) searchTargets(ctx context.Context, targets []core.Entity, active bool) error {
	var errs []error
	for _, ent := range targets {
		j, err := e.App.ActiveJob(ctx, ent.ID)
		if err != nil {
			continue // nothing needed for this one
		}
		if j.State != core.StateWanted {
			continue
		}
		if e.coveredByActive(ctx, ent) {
			continue // a season pack being downloaded already contains it
		}
		if err := e.searchJob(ctx, &j, active); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Candidates gathers and ranks the releases for an entity (interactive search).
func (e *Engine) Candidates(ctx context.Context, entityID int64, active bool) (decide.Result, error) {
	t, err := e.load(ctx, entityID)
	if err != nil {
		return decide.Result{}, err
	}
	cands, err := e.candidates(ctx, t, active)
	if err != nil {
		return decide.Result{}, err
	}
	return e.decide(ctx, t, cands), nil
}

func (e *Engine) candidates(ctx context.Context, t target, active bool) ([]decide.Candidate, error) {
	titles := t.handler.Titles(t.ent, t.parent)
	items, err := e.Index.ByTitles(ctx, t.ent.Kind, titles, 0)
	if err != nil {
		return nil, err
	}
	// Releases identified as this item by its provider ids, whatever title they carry (a
	// translated title, a title the catalogs list as an alternative): they are read as
	// releases of the item's own title.
	ids := t.ent.IDs
	if t.parent != nil {
		ids = t.parent.IDs
	}
	if byID, err := e.Index.ByIdents(ctx, t.ent.Kind, ids); err != nil {
		e.Log.Warn("identified releases", "entity_id", t.ent.ID, "err", err)
	} else if len(titles) > 0 {
		for _, it := range byID {
			it.Parsed.Kind, it.Parsed.Title = t.ent.Kind, titles[0]
			items = append(items, it)
		}
	}
	if active && e.Search != nil {
		found, err := e.Search.Search(ctx, t.handler.Query(t.ent, t.parent))
		if err != nil {
			e.Log.Warn("active search failed", "entity_id", t.ent.ID, "err", err)
		}
		items = append(items, found...)
	}
	missingInSeason := -1
	seen := map[string]bool{}
	var out []decide.Candidate
	for _, it := range items {
		key := strconv.FormatInt(it.SourceID, 10) + "|" + it.GUID
		if seen[key] {
			continue
		}
		seen[key] = true
		if !t.handler.Match(t.ent, t.parent, it.Parsed) {
			continue
		}
		c := decide.Candidate{Release: core.Release{Item: it.Item, EntityID: t.ent.ID}, SeenAt: it.SeenAt}
		if t.parent != nil && it.Parsed.FullSeason {
			if missingInSeason < 0 {
				missingInSeason = e.missingInSeason(ctx, t)
			}
			// Prefer a pack when several episodes of the season are missing, single
			// episodes otherwise (a pack would re-download what we have).
			if missingInSeason >= 2 {
				c.Bonus = 50_000
			} else {
				c.Bonus = -50_000
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// missingInSeason counts the monitored, aired episodes without a file in the target's season.
func (e *Engine) missingInSeason(ctx context.Context, t target) int {
	mon := true
	eps, err := e.App.Entities(ctx, store.EntityFilter{ParentID: t.parent.ID, Season: t.ent.Season, Monitored: &mon})
	if err != nil {
		return 0
	}
	n := 0
	for _, ep := range eps {
		if Available(ep, t.parent, e.now()) && !e.App.HasFile(ctx, ep.ID) {
			n++
		}
	}
	return n
}

// coveredByActive reports whether a download in progress for a sibling episode (a season
// or multi-episode pack) already contains ent.
func (e *Engine) coveredByActive(ctx context.Context, ent core.Entity) bool {
	if ent.ParentID == 0 {
		return false
	}
	h, err := e.Kinds.Get(ent.Kind)
	if err != nil {
		return false
	}
	parent, err := e.App.Entity(ctx, ent.ParentID)
	if err != nil {
		return false
	}
	jobs, err := e.App.Jobs(ctx, 0, core.StateGrabbed, core.StateDownloading, core.StateDownloaded, core.StateVerifying, core.StateUnpacking, core.StateImporting)
	if err != nil {
		return false
	}
	for _, j := range jobs {
		if j.EntityID == ent.ID {
			continue
		}
		sib, err := e.App.Entity(ctx, j.EntityID)
		if err != nil || sib.ParentID != ent.ParentID {
			continue
		}
		if h.Match(ent, &parent, j.Release.Parsed) {
			return true
		}
	}
	return false
}

func (e *Engine) decide(ctx context.Context, t target, cands []decide.Candidate) decide.Result {
	have := ""
	if e.App.HasFile(ctx, t.ent.ID) {
		have = e.App.BestQuality(ctx, t.ent.ID)
		if have == "" {
			have = t.profile.Max // a file of unknown quality: only obvious upgrades
		}
	}
	minutes, _ := strconv.Atoi(t.ent.Extra["runtime"])
	if minutes == 0 && t.parent != nil {
		minutes, _ = strconv.Atoi(t.parent.Extra["runtime"])
	}
	prof := t.profile
	if len(prof.Prefer.Languages) == 0 && e.Language != nil {
		if lang, _, _ := strings.Cut(e.Language(), "-"); lang != "" {
			prof.Prefer.Languages = []string{strings.ToLower(lang)}
		}
	}
	return decide.Decide(decide.Input{
		Profile: prof, Have: have, Minutes: minutes, Now: e.now(),
		Blocked: func(r core.Release) bool { return e.App.Blocked(ctx, r.SourceID, r.GUID, r.Title) },
	}, cands)
}

// searchJob moves a wanted job through searching to grabbed, or back to wanted.
func (e *Engine) searchJob(ctx context.Context, j *store.JobRow, active bool) error {
	if !e.claim(j.ID) {
		return nil
	}
	defer e.release(j.ID)
	t, err := e.load(ctx, j.EntityID)
	if err != nil {
		return err
	}
	if !e.NeedsDownload(ctx, t) {
		// Nothing to do any more (file imported meanwhile, unmonitored...): close the job.
		_ = j.Move(core.StateSearching)
		j.State = core.StateImported
		j.Error = "not needed any more"
		return e.App.SaveJob(ctx, j)
	}
	if err := j.Move(core.StateSearching); err != nil {
		return err
	}
	_ = e.App.SaveJob(ctx, j)
	cands, err := e.candidates(ctx, t, active)
	if err != nil {
		j.State = core.StateWanted
		_ = e.App.SaveJob(ctx, j)
		return err
	}
	if len(cands) > 0 {
		// The folder first: one that cannot be made stops here, not after the download.
		if err := e.ensureFolder(ctx, t); err != nil {
			j.State, j.Error = core.StateWanted, err.Error()
			e.publish(j, t.label())
			_ = e.App.SaveJob(ctx, j)
			return err
		}
	}
	res := e.decide(ctx, t, cands)
	if !res.WaitUntil.IsZero() {
		j.State, j.WaitUntil = core.StateWanted, res.WaitUntil
		j.Error = "delayed by the profile until " + res.WaitUntil.Format("2006-01-02 15:04")
		defer e.Wake() // the tracking loop sleeps until then
		return e.App.SaveJob(ctx, j)
	}
	for _, r := range res.Ranked {
		if err := e.grab(ctx, j, t, r); err != nil {
			e.Log.Warn("grab failed", "job_id", j.ID, "release", r.Title, "err", err)
			_ = e.App.Block(ctx, store.BlockEntry{SourceID: r.SourceID, GUID: r.GUID, Title: r.Title, Reason: "grab failed: " + err.Error(), EntityID: t.ent.ID})
			continue
		}
		return nil
	}
	j.State, j.WaitUntil = core.StateWanted, time.Time{}
	j.Error = fmt.Sprintf("no acceptable release (%d candidates, %d rejected)", len(cands), len(res.Rejections))
	e.publish(j, t.label())
	return e.App.SaveJob(ctx, j)
}

// GrabItem grabs a specific indexed item for an entity (interactive search).
// The user's choice overrides the profile; only a missing download client stops it.
func (e *Engine) GrabItem(ctx context.Context, entityID, itemID int64) error {
	it, err := e.Index.Item(ctx, itemID)
	if err != nil {
		return err
	}
	t, err := e.load(ctx, entityID)
	if err != nil {
		return err
	}
	jid, err := e.App.CreateJob(ctx, entityID, t.ent.Kind)
	if err != nil {
		return err
	}
	j, err := e.App.Job(ctx, jid)
	if err != nil {
		return err
	}
	if !e.claim(j.ID) {
		return errors.New("the job is busy, try again in a moment")
	}
	defer e.release(j.ID)
	if j.State != core.StateWanted {
		return fmt.Errorf("%s is already %s", t.label(), j.State)
	}
	if err := e.ensureFolder(ctx, t); err != nil {
		return err
	}
	_ = j.Move(core.StateSearching)
	return e.grab(ctx, &j, t, core.Release{Item: it.Item, EntityID: entityID})
}

// ensureFolder makes sure the folder of the item exists before a download starts: the one
// it has, or the one the kind's pattern gives a new item (then remembered).
func (e *Engine) ensureFolder(ctx context.Context, t target) error {
	top := t.ent
	if t.parent != nil {
		top = *t.parent
	}
	if top.Path == "" {
		if top.Path = t.handler.Folder(top); top.Path == "" {
			return nil
		}
		if _, err := e.App.SaveEntity(ctx, top); err != nil {
			return err
		}
	}
	dir := filepath.Join(t.root.Path, top.Path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("cannot create the folder %s: %w", dir, err)
	}
	return nil
}

func (e *Engine) grab(ctx context.Context, j *store.JobRow, t target, r core.Release) error {
	if e.Router == nil {
		return errors.New("no download clients")
	}
	client, err := e.Router().For(r.Ref)
	if err != nil {
		return err
	}
	ref, err := client.Add(ctx, r)
	if err != nil {
		return err
	}
	j.Release, j.Client, j.ClientRef, j.Error, j.Progress = r, client.Name(), ref, "", 0
	j.WaitUntil, j.ProgressAt = time.Time{}, e.now()
	if err := j.Move(core.StateGrabbed); err != nil {
		return err
	}
	if err := j.Move(core.StateDownloading); err != nil {
		return err
	}
	if err := e.App.SaveJob(ctx, j); err != nil {
		return err
	}
	_ = e.App.AddHistory(ctx, t.ent.ID, "grabbed", r.Title, map[string]string{"client": client.Name(), "quality": r.Parsed.Quality, "job": strconv.FormatInt(j.ID, 10)})
	e.Log.Info("grabbed", "job_id", j.ID, "entity_id", t.ent.ID, "release", r.Title, "client", client.Name())
	e.publish(j, t.label())
	e.announce(ctx, core.EventGrab, "Grabbed "+t.label(), r.Title)
	e.Wake() // start tracking it
	return nil
}

// Fail marks a job failed, blocklists its release, removes the download and searches again.
func (e *Engine) Fail(ctx context.Context, j *store.JobRow, reason string, block bool) {
	t, terr := e.load(ctx, j.EntityID)
	label := j.Release.Title
	if terr == nil {
		label = t.label()
	}
	e.Log.Warn("job failed", "job_id", j.ID, "entity_id", j.EntityID, "release", j.Release.Title, "reason", reason)
	if block && j.Release.Title != "" {
		_ = e.App.Block(ctx, store.BlockEntry{SourceID: j.Release.SourceID, GUID: j.Release.GUID, Title: j.Release.Title, Reason: reason, EntityID: j.EntityID})
	}
	if j.ClientRef != "" && e.Router != nil {
		if c, err := e.Router().ByName(j.Client); err == nil {
			if err := c.Remove(ctx, j.ClientRef, true); err != nil {
				e.Log.Warn("remove failed download", "job_id", j.ID, "err", err)
			}
		}
	}
	_ = e.App.AddHistory(ctx, j.EntityID, "failed", j.Release.Title, map[string]string{"reason": reason})
	e.announce(ctx, core.EventFailure, "Download failed: "+label, reason)
	if j.State != core.StateFailed {
		_ = j.Move(core.StateFailed)
	}
	j.Error = reason
	_ = e.App.SaveJob(ctx, j)
	e.publish(j, label)
	// failed → wanted: next candidate.
	if err := j.Move(core.StateWanted); err == nil {
		j.Attempts++
		j.ClientRef, j.Client, j.Path, j.Progress, j.Files, j.Imported = "", "", "", 0, nil, nil
		j.Release = core.Release{}
		// If the immediate re-search below loses the race for the job (it is still claimed
		// by the failing step), the next tick searches it.
		j.WaitUntil = e.now()
		_ = e.App.SaveJob(ctx, j)
		e.Wake()
		go func(id int64) {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			jj, err := e.App.Job(sctx, id)
			if err == nil && jj.State == core.StateWanted {
				if err := e.searchJob(sctx, &jj, true); err != nil {
					e.Log.Warn("re-search failed", "job_id", id, "err", err)
				}
			}
		}(j.ID)
	}
}

// Cancel removes an active download and closes its job; block also blocklists the release.
func (e *Engine) Cancel(ctx context.Context, jobID int64, block bool) error {
	j, err := e.App.Job(ctx, jobID)
	if err != nil {
		return err
	}
	if j.State.Final() {
		return nil
	}
	if !e.claim(j.ID) {
		return errors.New("the job is being processed")
	}
	defer e.release(j.ID)
	if j.ClientRef != "" && e.Router != nil {
		if c, err := e.Router().ByName(j.Client); err == nil {
			_ = c.Remove(ctx, j.ClientRef, true)
		}
	}
	if block && j.Release.Title != "" {
		_ = e.App.Block(ctx, store.BlockEntry{SourceID: j.Release.SourceID, GUID: j.Release.GUID, Title: j.Release.Title, Reason: "removed by a user", EntityID: j.EntityID})
	}
	_ = e.App.AddHistory(ctx, j.EntityID, "cancelled", j.Release.Title, nil)
	j.State, j.Error, j.ClientRef = core.StateFailed, "cancelled by a user", ""
	return e.App.SaveJob(ctx, &j)
}
