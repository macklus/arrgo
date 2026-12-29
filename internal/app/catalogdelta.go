package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/macklus/arrgo/internal/catalog/metadb"
	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/prebuilt"
	"github.com/macklus/arrgo/internal/kit/ghrelease"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// The catalogs worker (`arrgo catalog worker`, run every day by a GitHub Actions workflow in
// the owner's private catalogs repository) keeps IMDb and TMDB up to date there, so the
// instance never indexes them itself. Next to the full backup of each catalog (the usual
// arrgo-catalog-<provider>-<backup> release) it publishes the release
// arrgo-delta-<provider>: delta.json and one zstd ndjson file with every title changed (or
// removed) since that full backup, each with the time it changed. Every night the instance
// stores only the changes newer than its catalog; it downloads the full backup only when it
// is older than the delta's start (a new installation, or one off for longer than a week).

const (
	// SettingGitHubNightly is the local time ("HH:MM", "" = off) at which the catalogs the
	// worker keeps are updated from GitHub.
	SettingGitHubNightly = "catalog.github.nightly"
	// settingGitHubNightlyLast is the day ("2006-01-02") of the last nightly update.
	settingGitHubNightlyLast = "catalog.github.nightly_last"

	githubDeltaPrefix = "arrgo-delta-"
	deltaManifestName = "delta.json"
	// DeltaFormat is the delta.json format this build reads and writes.
	DeltaFormat = 1
	// nightlyCheckEvery is how often the nightly update checks the clock.
	nightlyCheckEvery = 10 * time.Minute
)

// workerProviders are the catalogs the worker keeps (they may not be redistributed, so
// they live only in the owner's private repository).
var workerProviders = []string{"imdb", "tmdb"}

// catalogDelta is delta.json.
type catalogDelta struct {
	Format   int    `json:"format"`
	Provider string `json:"provider"`
	Schema   string `json:"schema"` // last meta migration of the worker's database
	// Base is the tag of the full backup the changes start from; From is its last_sync and
	// To the worker's last_sync once the changes are in (both unix seconds).
	Base    string            `json:"base"`
	From    int64             `json:"from"`
	To      int64             `json:"to"`
	Count   int               `json:"count"`
	File    string            `json:"file"`
	Size    int64             `json:"size"`
	SHA256  string            `json:"sha256"`
	State   map[string]string `json:"state"` // the worker's bookkeeping values (last_sync, dataset...)
	BuiltAt time.Time         `json:"built_at"`
}

func githubDeltaTag(prov string) string { return githubDeltaPrefix + prov }

// fetchDelta reads delta.json of a provider's delta release (ok false when there is none).
func fetchDelta(ctx context.Context, c *ghrelease.Client, rels []ghrelease.Release, prov string) (catalogDelta, ghrelease.Release, bool, error) {
	i := slices.IndexFunc(rels, func(r ghrelease.Release) bool { return r.Tag == githubDeltaTag(prov) && !r.Draft })
	if i < 0 {
		return catalogDelta{}, ghrelease.Release{}, false, nil
	}
	rel := rels[i]
	if _, ok := rel.Asset(deltaManifestName); !ok {
		return catalogDelta{}, rel, false, nil
	}
	client, base := c.FileClient(rel)
	body, err := prebuilt.Fetch(ctx, client, base+"/"+deltaManifestName)
	if err != nil {
		return catalogDelta{}, rel, false, err
	}
	defer body.Close()
	var d catalogDelta
	if err := json.NewDecoder(io.LimitReader(body, 4<<20)).Decode(&d); err != nil {
		return d, rel, false, fmt.Errorf("delta.json: %w", err)
	}
	if d.Format != DeltaFormat {
		return d, rel, false, fmt.Errorf("delta format %d is not supported by this version (%d): update arrgo", d.Format, DeltaFormat)
	}
	if d.Provider != prov {
		return d, rel, false, fmt.Errorf("the delta is of %q", d.Provider)
	}
	return d, rel, true, nil
}

// downloadDelta fetches the delta's file to dst, checking its size and hash.
func downloadDelta(ctx context.Context, client *http.Client, base string, d catalogDelta, dst string, progress func(done, total int64)) (err error) {
	body, err := prebuilt.Fetch(ctx, client, base+"/"+d.File)
	if err != nil {
		return err
	}
	defer body.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(dst)
		}
	}()
	h := sha256.New()
	var got int64
	n, err := io.Copy(io.MultiWriter(out, h, countFunc(func(n int64) {
		got += n
		if progress != nil {
			progress(got, d.Size)
		}
	})), io.LimitReader(body, d.Size+1))
	if err != nil {
		return err
	}
	if n != d.Size || hex.EncodeToString(h.Sum(nil)) != d.SHA256 {
		return errors.New("the delta does not match delta.json")
	}
	return nil
}

// applyDeltaFile stores the changes of a downloaded delta file newer than after.
func applyDeltaFile(ctx context.Context, db *metadb.DB, path string, after int64, progress func(int)) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return 0, err
	}
	defer dec.Close()
	return db.ApplyDelta(ctx, dec, after, progress)
}

// --- the instance side ---------------------------------------------------------------

// nightlyOn reports whether the catalogs the worker keeps are updated from GitHub.
func (a *App) nightlyOn(ctx context.Context) bool {
	if _, ok := a.githubClient(ctx); !ok {
		return false
	}
	_, ok := parseClock(a.Repo.Setting(ctx, SettingGitHubNightly, ""))
	return ok
}

// fromWorker reports whether a catalog is kept by the GitHub worker: the nightly update is
// on and the catalog was updated from a delta. Its own update from the provider and its
// automatic backup to GitHub are then skipped (the worker does both).
func (a *App) fromWorker(ctx context.Context, prov string) bool {
	return slices.Contains(workerProviders, prov) && a.nightlyOn(ctx) && a.Repo.Setting(ctx, catalogKey(prov, "delta_to"), "") != ""
}

// parseClock reads "HH:MM".
func parseClock(s string) (time.Duration, bool) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute, true
}

// SetGitHubNightly sets the time of the nightly update ("" = off).
func (a *App) SetGitHubNightly(ctx context.Context, clock string) error {
	clock = strings.TrimSpace(clock)
	if clock != "" {
		d, ok := parseClock(clock)
		if !ok {
			return errors.New("the time must be HH:MM, e.g. 05:00")
		}
		clock = fmt.Sprintf("%02d:%02d", int(d.Hours()), int(d.Minutes())%60)
	}
	return a.Repo.SetSetting(ctx, SettingGitHubNightly, clock)
}

// nightlyGitHub runs on its own short cycle: once a day, after the time set, every enabled
// catalog the worker keeps is updated from GitHub.
func (a *App) nightlyGitHub(ctx context.Context) {
	if !a.nightlyOn(ctx) {
		return
	}
	at, _ := parseClock(a.Repo.Setting(ctx, SettingGitHubNightly, ""))
	now := time.Now()
	day := now.Format(time.DateOnly)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if now.Before(midnight.Add(at)) || a.Repo.Setting(ctx, settingGitHubNightlyLast, "") == day {
		return
	}
	_ = a.Repo.SetSetting(ctx, settingGitHubNightlyLast, day)
	n, err := a.UpdateFromWorker(ctx)
	if err != nil {
		a.Log.Warn("nightly update from github not started", "err", err)
		return
	}
	a.Log.Info("nightly update from github started", "catalogs", n)
}

// UpdateFromWorker starts, in the background, the update from GitHub of every enabled
// catalog the worker keeps, and returns how many started.
func (a *App) UpdateFromWorker(ctx context.Context) (int, error) {
	if _, ok := a.githubClient(ctx); !ok {
		return 0, errors.New("connect a GitHub repository first")
	}
	n := 0
	var errs []string
	for _, prov := range workerProviders {
		if a.MetaDBs[prov] == nil || !a.CatalogEnabled(prov) {
			continue
		}
		if err := a.startCatalog(prov, catalogRun{delta: true}); err != nil {
			errs = append(errs, prov+": "+err.Error())
			continue
		}
		n++
	}
	if n == 0 && len(errs) > 0 {
		return 0, errors.New(strings.Join(errs, "; "))
	}
	if n == 0 {
		return 0, errors.New("turn on the IMDb or TMDB catalog first")
	}
	return n, nil
}

// applyRemoteDelta brings a catalog up to date from the worker's releases: the full backup
// first when the catalog is older than the delta's start, then the changes it lacks.
func (a *App) applyRemoteDelta(ctx context.Context, def catalogDef) error {
	prov := def.Provider
	c, ok := a.githubClient(ctx)
	if !ok {
		return errors.New("no GitHub repository connected")
	}
	rels, err := c.Releases(ctx)
	if err != nil {
		return err
	}
	d, rel, ok, err := fetchDelta(ctx, c, rels, prov)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("the GitHub repository has no update of this catalog yet: run the catalogs workflow there")
	}
	migrations, err := store.MigrationFiles("meta")
	if err != nil {
		return err
	}
	if !slices.Contains(migrations, d.Schema) {
		return fmt.Errorf("the worker runs a newer arrgo (schema %s): update arrgo", d.Schema)
	}
	db := a.MetaDBs[prov]
	last, _ := strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
	if last == 0 || last < d.From {
		// Too old for the changes: the full backup first (the only big download).
		full, ok := newestCatalogRelease(rels, prov)
		if !ok {
			return errors.New("the GitHub repository has no full backup of this catalog")
		}
		a.Log.Info("catalog older than the worker's changes: importing its full backup first", "provider", prov, "release", full.Tag)
		from, err := a.restoreRemoteCatalog(ctx, def, full.Tag)
		if err != nil {
			return err
		}
		a.Log.Info("catalog imported", "provider", prov, "from", from)
		last, _ = strconv.ParseInt(db.State(ctx, "last_sync"), 10, 64)
		if last < d.From {
			return errors.New("the full backup in GitHub is older than the worker's changes: run the catalogs workflow again")
		}
	}
	applied := 0
	if d.To > last {
		client, base := c.FileClient(rel)
		tmp := a.Cfg.MetaPath(prov) + ".delta"
		defer os.Remove(tmp)
		a.setCatalogPhase(prov, "Updating from GitHub: downloading the changes…")
		if err := downloadDelta(ctx, client, base, d, tmp, func(done, total int64) {
			a.setCatalogPhase(prov, "Updating from GitHub: downloading "+views.HumanSize(done)+" of "+views.HumanSize(total))
			a.setCatalogProgress(prov, metanode.Progress{Stage: 1, Stages: 2, Label: d.File, Done: done, Total: total})
		}); err != nil {
			return err
		}
		a.setCatalogPhase(prov, "Updating from GitHub: storing the changes…")
		applied, err = applyDeltaFile(ctx, db, tmp, last, func(n int) {
			a.setCatalogPhase(prov, "Updating from GitHub: "+strconv.Itoa(n)+" changes stored")
			a.setCatalogProgress(prov, metanode.Progress{Stage: 2, Stages: 2, Label: "changes", Done: int64(n), Total: int64(max(d.Count, n))})
		})
		if err != nil {
			return err
		}
		state := map[string]string{}
		for k, v := range d.State {
			if k != metadb.StateProvider && k != metanode.StateLimited {
				state[k] = v
			}
		}
		state["last_sync"] = strconv.FormatInt(d.To, 10)
		if err := db.SetStates(ctx, state); err != nil {
			return err
		}
	}
	bg := context.WithoutCancel(ctx)
	_ = a.Repo.SetSetting(bg, catalogKey(prov, "delta_to"), strconv.FormatInt(d.To, 10))
	_ = a.Repo.SetSetting(bg, catalogKey(prov, "error"), "")
	msg := fmt.Sprintf("Updated from GitHub %s: %d changes, up to %s.", time.Now().Format("2 Jan 2006 15:04"), applied,
		time.Unix(d.To, 0).Format("2 Jan 2006 15:04"))
	a.setCatalogGitHubResult(prov, msg)
	a.Log.Info("catalog updated from github", "provider", prov, "changes", applied, "to", time.Unix(d.To, 0).UTC())
	return nil
}
