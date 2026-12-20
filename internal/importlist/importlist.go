// Package importlist adds items from external lists (a TMDB list, TMDB's popular titles, a
// Trakt list, watchlist or chart, or a plain-text file of ids) to the library, skipping what is already there and the
// exclusion list.
package importlist

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"github.com/macklus/arrgo/internal/kit/schedule"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

// Lists is what import lists need from TMDB.
type Lists interface {
	List(ctx context.Context, id string) ([]core.Entity, error)
	Popular(ctx context.Context, kind core.MediaKind) ([]core.Entity, error)
}

// TraktLists is what import lists need from Trakt (public data only). Entities carry
// their tmdb, imdb and tvdb ids.
type TraktLists interface {
	List(ctx context.Context, user, slug string) ([]core.Entity, error)
	Watchlist(ctx context.Context, user string) ([]core.Entity, error)
	Popular(ctx context.Context, kind core.MediaKind, limit int) ([]core.Entity, error)
	Trending(ctx context.Context, kind core.MediaKind, limit int) ([]core.Entity, error)
}

// Runner syncs the enabled import lists.
type Runner struct {
	App   store.App
	TMDB  Lists
	Trakt TraktLists // nil: Trakt lists fail with "Trakt is not connected"
	Meta  interface {
		Get(ctx context.Context, kind core.MediaKind, id string) (*core.Entity, error)
	}
	Add   func(ctx context.Context, e core.Entity, search bool) (int64, error)
	Fetch core.Fetcher
	Log   *slog.Logger
}

// candidate is a list entry: kind plus provider key.
type candidate struct {
	kind core.MediaKind
	prov string
	id   string
	ent  *core.Entity
}

func (r *Runner) entries(ctx context.Context, c store.Component) ([]candidate, error) {
	kind := core.MediaKind(c.Get("kind"))
	if !kind.Valid() {
		kind = core.KindMovie
	}
	var out []candidate
	switch c.Type {
	case "tmdb_list", "tmdb_popular":
		var ents []core.Entity
		var err error
		if c.Type == "tmdb_list" {
			ents, err = r.TMDB.List(ctx, c.Get("list_id"))
		} else {
			ents, err = r.TMDB.Popular(ctx, kind)
		}
		if err != nil {
			return nil, err
		}
		limit := c.Int("limit", 0)
		for i, e := range ents {
			if limit > 0 && i >= limit {
				break
			}
			e := e
			out = append(out, candidate{kind: e.Kind, prov: "tmdb", id: e.IDs["tmdb"], ent: &e})
		}
	case "trakt_list", "trakt_watchlist", "trakt_popular", "trakt_trending":
		if r.Trakt == nil {
			return nil, errors.New("trakt is not connected (Settings → Providers → Metadata providers)")
		}
		var ents []core.Entity
		var err error
		limit := c.Int("limit", 0)
		switch c.Type {
		case "trakt_list":
			ents, err = r.Trakt.List(ctx, c.Get("user"), c.Get("list"))
		case "trakt_watchlist":
			ents, err = r.Trakt.Watchlist(ctx, c.Get("user"))
		case "trakt_popular":
			ents, err = r.Trakt.Popular(ctx, kind, limit)
		default:
			ents, err = r.Trakt.Trending(ctx, kind, limit)
		}
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if limit > 0 && len(out) >= limit {
				break
			}
			// Details come from TMDB: entries without a tmdb id cannot be added.
			if e.IDs["tmdb"] == "" || (e.Kind != core.KindMovie && e.Kind != core.KindTV) {
				continue
			}
			e := e
			out = append(out, candidate{kind: e.Kind, prov: "tmdb", id: e.IDs["tmdb"], ent: &e})
		}
	case "ids":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Get("url"), nil)
		if err != nil {
			return nil, err
		}
		var resp *http.Response
		if r.Fetch != nil {
			resp, err = r.Fetch.Do(ctx, req)
		} else {
			resp, err = http.DefaultClient.Do(req)
		}
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		sc := bufio.NewScanner(io.LimitReader(resp.Body, 4<<20))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			prov, id, ok := strings.Cut(line, ":")
			if !ok || line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			out = append(out, candidate{kind: kind, prov: strings.ToLower(prov), id: strings.TrimSpace(id)})
		}
	default:
		return nil, fmt.Errorf("unknown import list type %q", c.Type)
	}
	return out, nil
}

// SyncList adds the new items of one list and returns how many were added.
func (r *Runner) SyncList(ctx context.Context, c store.Component) (int, error) {
	cands, err := r.entries(ctx, c)
	if err != nil {
		return 0, err
	}
	added := 0
	for _, cd := range cands {
		if cd.id == "" {
			continue
		}
		key := cd.prov + ":" + cd.id
		if r.App.Excluded(ctx, cd.kind, key) {
			continue
		}
		if _, err := r.App.EntityByProviderID(ctx, cd.kind, cd.prov, cd.id); err == nil {
			continue
		}
		ent := cd.ent
		if r.Meta != nil && (cd.prov == "tmdb" || cd.prov == "mbid" || cd.prov == "olid") {
			if full, err := r.Meta.Get(ctx, cd.kind, cd.id); err == nil {
				ent = full
			}
		}
		if ent == nil {
			continue // ids without metadata cannot be added
		}
		e := *ent
		e.Kind, e.Monitored = cd.kind, !c.Bool("unmonitored")
		if e.Extra == nil {
			e.Extra = map[string]string{}
		}
		e.Extra["import_list"] = c.Name
		if cd.kind == core.KindTV {
			mon := c.Get("monitor")
			if mon == "" {
				mon = "all"
			}
			e.Extra["monitor"] = mon
			for i := range e.Children {
				e.Children[i].Monitored = e.Children[i].Season > 0 && mon != "none"
			}
		}
		if _, err := r.Add(ctx, e, c.Bool("search")); err != nil {
			if r.Log != nil {
				r.Log.Warn("import list add", "list", c.Name, "item", e.Title, "err", err)
			}
			continue
		}
		added++
	}
	if r.Log != nil && added > 0 {
		r.Log.Info("import list synced", "list", c.Name, "added", added)
	}
	return added, nil
}

// SyncAll syncs every enabled list whose interval passed.
func (r *Runner) SyncAll(ctx context.Context, force bool) (int, error) {
	lists, err := r.App.Components(ctx, store.TableImportLists)
	if err != nil {
		return 0, err
	}
	total := 0
	var errs []error
	for _, c := range lists {
		if !c.Enabled {
			continue
		}
		key := fmt.Sprintf("import_list_synced:%d", c.ID)
		last, _ := time.Parse(time.RFC3339, r.App.Setting(ctx, key, ""))
		if !force && time.Since(last) < time.Duration(c.Interval)*time.Second {
			continue
		}
		n, err := r.SyncList(ctx, c)
		total += n
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Name, err))
			continue
		}
		_ = r.App.SetSetting(ctx, key, time.Now().UTC().Format(time.RFC3339))
	}
	return total, errors.Join(errs...)
}

// Run checks the lists every interval, aligned to the background cycle (each list syncs when
// its own interval is due).
func (r *Runner) Run(ctx context.Context, every time.Duration) {
	schedule.Every(ctx, every, func(ctx context.Context) {
		if _, err := r.SyncAll(ctx, false); err != nil && r.Log != nil {
			r.Log.Warn("import lists", "err", err)
		}
	})
}
