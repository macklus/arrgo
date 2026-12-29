package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/catalog/metanode"
	"github.com/macklus/arrgo/internal/catalog/prebuilt"
	"github.com/macklus/arrgo/internal/kit/ghrelease"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// The local catalogs' backups kept in the owner's own private GitHub repository, as release
// assets: one release per catalog (arrgo-catalog-<provider>-<backup>), its parts (at most
// 1 GiB each, below GitHub's 2 GiB per asset) and manifest.json. A release is uploaded as a
// draft and published once complete, then the older ones of that catalog are deleted: the
// published release is always a whole backup. A new installation imports the catalogs from
// there instead of downloading them from the providers, and they update from that point.
//
// Like the local backups, a release holds only the catalog's content: nothing of the app.

const (
	SettingGitHubRepo    = "catalog.github.repo"    // owner/name
	SettingGitHubToken   = "catalog.github.token"   // fine-grained token, Contents: Read and write
	SettingGitHubExpires = "catalog.github.expires" // when the token expires (RFC 3339, "" = never)
	SettingGitHubResult  = "catalog.github.result"  // the last connection check

	// githubTagPrefix starts the tags of the catalogs' releases.
	githubTagPrefix = "arrgo-catalog-"
	// catalogUploadEvery is the least time between two uploads of a catalog.
	catalogUploadEvery = 7 * 24 * time.Hour
	// catalogUploadTries is how many times an asset is sent before the upload gives up.
	catalogUploadTries = 3
)

func init() {
	for _, d := range catalogDefs {
		views.CatalogOrder = append(views.CatalogOrder, d.Provider)
	}
}

// catalogPushRetryWait is the wait before sending an asset again (shorter in tests).
var catalogPushRetryWait = 30 * time.Second

// githubTag is the tag of the release holding a catalog's backup.
func githubTag(prov, backup string) string { return githubTagPrefix + prov + "-" + backup }

// githubClient is the client of the connected repository (ok false when none is).
func (a *App) githubClient(ctx context.Context) (*ghrelease.Client, bool) {
	repo, token := a.Repo.Setting(ctx, SettingGitHubRepo, ""), a.Repo.Setting(ctx, SettingGitHubToken, "")
	if repo == "" || token == "" {
		return nil, false
	}
	return &ghrelease.Client{API: a.githubAPI, Repo: repo, Token: token}, true
}

// ConnectGitHub checks the repository and the token (it must reach a private repository with
// at least one commit and be able to write releases) and stores them. An empty token keeps the
// stored one.
func (a *App) ConnectGitHub(ctx context.Context, repoText, token string) error {
	repo, err := ghrelease.ParseRepo(repoText)
	if err != nil {
		return err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		token = a.Repo.Setting(ctx, SettingGitHubToken, "")
	}
	if token == "" {
		return errors.New("paste the token")
	}
	c := &ghrelease.Client{API: a.githubAPI, Repo: repo, Token: token}
	r, err := c.Check(ctx)
	if err != nil {
		return err
	}
	if !r.Private {
		return errors.New(repo + " is public: the catalogs go only to a private repository")
	}
	if err := c.CheckWrite(ctx); err != nil {
		return err
	}
	for k, v := range map[string]string{SettingGitHubRepo: repo, SettingGitHubToken: token, SettingGitHubExpires: "",
		SettingGitHubResult: "Connected " + time.Now().Format("2 Jan 2006 15:04") + "."} {
		if err := a.Repo.SetSetting(ctx, k, v); err != nil {
			return err
		}
	}
	if !r.Expires.IsZero() {
		_ = a.Repo.SetSetting(ctx, SettingGitHubExpires, r.Expires.UTC().Format(time.RFC3339))
	}
	a.Log.Info("github repository connected for the catalogs", "repo", repo)
	return nil
}

// DisconnectGitHub forgets the repository and the token; what was uploaded stays there.
func (a *App) DisconnectGitHub(ctx context.Context) error {
	for _, k := range []string{SettingGitHubRepo, SettingGitHubToken, SettingGitHubExpires, SettingGitHubResult} {
		if err := a.Repo.SetSetting(ctx, k, ""); err != nil {
			return err
		}
	}
	return nil
}

// GitHubCatalogs describes the connected repository and the newest catalog of each provider
// published in it.
func (a *App) GitHubCatalogs(ctx context.Context) views.GitHubCatalogs {
	out := views.GitHubCatalogs{Repo: a.Repo.Setting(ctx, SettingGitHubRepo, ""), Message: a.Repo.Setting(ctx, SettingGitHubResult, ""),
		Remote: map[string]views.RemoteCatalog{}, Nightly: a.Repo.Setting(ctx, SettingGitHubNightly, "")}
	if t, err := time.Parse(time.RFC3339, a.Repo.Setting(ctx, SettingGitHubExpires, "")); err == nil {
		out.Expires = t
	}
	c, ok := a.githubClient(ctx)
	if !ok {
		return out
	}
	out.Connected = true
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rels, err := c.Releases(ctx)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	for _, d := range catalogDefs {
		rel, ok := newestCatalogRelease(rels, d.Provider)
		if !ok {
			continue
		}
		client, base := c.FileClient(rel)
		m, err := prebuilt.FetchManifest(ctx, client, base)
		if err != nil || m.Provider != d.Provider {
			continue
		}
		rc := views.RemoteCatalog{Provider: d.Provider, Label: d.Label, Tag: rel.Tag, At: m.BuiltAt, Size: m.Size}
		for _, p := range m.Parts {
			rc.Packed += p.Size
		}
		for _, n := range m.Items {
			rc.Items += n
		}
		if m.LastSync > 0 {
			rc.LastSync = time.Unix(m.LastSync, 0)
		}
		out.Remote[d.Provider] = rc
	}
	for _, prov := range workerProviders {
		def, _ := catalogDefOf(prov)
		d, _, ok, err := fetchDelta(ctx, c, rels, prov)
		switch {
		case err != nil:
			out.Deltas = append(out.Deltas, views.RemoteDelta{Label: def.Label, Error: err.Error()})
		case ok:
			out.Deltas = append(out.Deltas, views.RemoteDelta{Label: def.Label, To: time.Unix(d.To, 0), Count: d.Count, Size: d.Size})
		}
	}
	return out
}

// newestCatalogRelease is the newest published release of a provider's catalog.
func newestCatalogRelease(rels []ghrelease.Release, prov string) (ghrelease.Release, bool) {
	var best ghrelease.Release
	found := false
	for _, r := range rels {
		if r.Draft || !strings.HasPrefix(r.Tag, githubTagPrefix+prov+"-") {
			continue
		}
		if !found || r.Tag > best.Tag { // the backup's name sorts by time
			best, found = r, true
		}
	}
	return best, found
}

// UploadCatalog uploads the newest backup of a catalog to GitHub in the background, backing
// the catalog up first when it changed since its newest backup (an outdated backup is never
// uploaded). Asked while the catalog is being backed up, that backup is uploaded when it ends.
func (a *App) UploadCatalog(prov string) error {
	ctx := context.Background()
	if _, ok := a.githubClient(ctx); !ok {
		return errors.New("connect a GitHub repository first")
	}
	if _, ok := catalogDefOf(prov); !ok || a.MetaDBs[prov] == nil {
		return fmt.Errorf("unknown provider %q", prov)
	}
	if a.uploadRunning(prov) {
		return errors.New("it is already uploading")
	}
	a.catalogs.mu.Lock()
	_, running := a.catalogs.running[prov]
	task := a.catalogs.task[prov]
	if running && task == catalogTaskBackingUp {
		// Being backed up now: that backup is uploaded when it ends.
		if a.catalogs.uploadAfter == nil {
			a.catalogs.uploadAfter = map[string]bool{}
		}
		a.catalogs.uploadAfter[prov] = true
		a.catalogs.mu.Unlock()
		return nil
	}
	a.catalogs.mu.Unlock()
	if running {
		return errors.New("it is " + ifEmpty(task, "running") + " now: upload it when that ends")
	}
	if bs := a.localBackups(prov); len(bs) > 0 && !bs[0].LastSync.Before(a.catalogLastSync(prov)) {
		return a.startUpload(prov, bs[0].Name)
	}
	return a.startCatalog(prov, catalogRun{backup: true, upload: true})
}

// RestoreCatalogFromGitHub replaces a catalog's content with its release in GitHub, in the
// background; like any import, nothing of the app changes.
func (a *App) RestoreCatalogFromGitHub(prov, tag string) error {
	if _, ok := a.githubClient(context.Background()); !ok {
		return errors.New("connect a GitHub repository first")
	}
	if !strings.HasPrefix(tag, githubTagPrefix+prov+"-") {
		return errors.New("that release is not of this catalog")
	}
	a.setCatalogBackupResult(prov, "")
	return a.startCatalog(prov, catalogRun{remote: tag})
}

func (a *App) catalogLastSync(prov string) time.Time {
	last, _ := strconv.ParseInt(a.MetaDBs[prov].State(context.Background(), "last_sync"), 10, 64)
	return time.Unix(last, 0)
}

// localBackups are the complete backup folders of a catalog, newest first.
func (a *App) localBackups(prov string) []views.CatalogBackup {
	var out []views.CatalogBackup
	for _, b := range a.catalogBackups(prov) {
		if !b.File {
			out = append(out, b)
		}
	}
	return out
}

// autoUploadCatalog runs after a successful update of a catalog, in its turn: with a GitHub
// repository connected and no upload in the last week, the catalog is backed up (unless its
// newest backup is current) and that backup uploaded in the background.
func (a *App) autoUploadCatalog(ctx context.Context, def catalogDef) {
	prov := def.Provider
	if ctx.Err() != nil || a.uploadRunning(prov) {
		return
	}
	if _, ok := a.githubClient(ctx); !ok || a.fromWorker(ctx, prov) {
		return // the GitHub worker uploads the catalogs it keeps
	}
	if last, _ := strconv.ParseInt(a.Repo.Setting(ctx, catalogKey(prov, "github_pushed"), ""), 10, 64); last > 0 &&
		time.Since(time.Unix(last, 0)) < catalogUploadEvery {
		return
	}
	name := ""
	if bs := a.localBackups(prov); len(bs) > 0 && !bs[0].LastSync.Before(a.catalogLastSync(prov)) {
		name = bs[0].Name
	} else {
		final, err := a.backUpCatalog(ctx, def)
		if err != nil {
			if ctx.Err() == nil {
				a.setCatalogGitHubResult(prov, "Not uploaded: the backup failed: "+err.Error())
			}
			return
		}
		name = filepath.Base(final)
	}
	if err := a.startUpload(prov, name); err != nil {
		a.Log.Warn("catalog upload not started", "provider", prov, "err", err)
	}
}

func (a *App) setCatalogGitHubResult(prov, msg string) {
	_ = a.Repo.SetSetting(context.Background(), catalogKey(prov, "github_result"), msg)
}

// catalogUpload is an upload in progress.
type catalogUpload struct {
	backup      string // the backup folder being uploaded: not pruned meanwhile
	since       time.Time
	done, total int64
	phase       string
}

func (a *App) uploadRunning(prov string) bool {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	_, ok := a.catalogs.uploads[prov]
	return ok
}

// uploadingBackup is the backup folder of a catalog being uploaded ("" = none).
func (a *App) uploadingBackup(prov string) string {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	return a.catalogs.uploads[prov].backup
}

func (a *App) setUpload(prov string, f func(u *catalogUpload)) {
	a.catalogs.mu.Lock()
	defer a.catalogs.mu.Unlock()
	if u, ok := a.catalogs.uploads[prov]; ok {
		f(&u)
		a.catalogs.uploads[prov] = u
	}
}

// startUpload uploads a backup folder of a catalog in the background. Uploads do not take the
// catalogs' turn: they only read the backup, and take hours on a home connection. One that
// is cut by a restart goes on at the next start, from the last complete part.
func (a *App) startUpload(prov, backup string) error {
	a.catalogs.mu.Lock()
	if a.catalogs.uploads == nil {
		a.catalogs.uploads = map[string]catalogUpload{}
	}
	if _, busy := a.catalogs.uploads[prov]; busy {
		a.catalogs.mu.Unlock()
		return errors.New("it is already uploading")
	}
	a.catalogs.uploads[prov] = catalogUpload{backup: backup, since: time.Now(), phase: "Uploading to GitHub…"}
	a.catalogs.mu.Unlock()
	_ = a.Repo.SetSetting(context.Background(), catalogKey(prov, "github_pending"), backup)
	go func() {
		ctx := a.ctx
		if ctx == nil {
			ctx = context.Background()
		}
		defer func() {
			a.catalogs.mu.Lock()
			delete(a.catalogs.uploads, prov)
			a.catalogs.mu.Unlock()
		}()
		err := a.pushCatalogBackup(ctx, prov, backup)
		if ctx.Err() != nil {
			a.Log.Info("catalog upload stopped: it goes on with arrgo", "provider", prov)
			return
		}
		bg := context.WithoutCancel(ctx)
		_ = a.Repo.SetSetting(bg, catalogKey(prov, "github_pending"), "")
		if err != nil {
			a.Log.Warn("catalog upload failed", "provider", prov, "err", err)
			a.setCatalogGitHubResult(prov, "Upload failed: "+err.Error())
			return
		}
		_ = a.Repo.SetSetting(bg, catalogKey(prov, "github_pushed"), strconv.FormatInt(time.Now().Unix(), 10))
		a.pruneCatalogBackups(prov)
	}()
	return nil
}

// resumeUploads goes on, at start-up, with the uploads cut by a restart.
func (a *App) resumeUploads(ctx context.Context) {
	if _, ok := a.githubClient(ctx); !ok {
		return
	}
	for _, d := range catalogDefs {
		name := a.Repo.Setting(ctx, catalogKey(d.Provider, "github_pending"), "")
		if name == "" {
			continue
		}
		if _, err := readManifest(filepath.Join(a.Cfg.CatalogBackupDir(), d.Provider, name)); err != nil {
			_ = a.Repo.SetSetting(ctx, catalogKey(d.Provider, "github_pending"), "")
			continue
		}
		if err := a.startUpload(d.Provider, name); err == nil {
			a.Log.Info("catalog upload resumed", "provider", d.Provider, "backup", name)
		}
	}
}

// pushCatalogBackup uploads one backup folder as a draft release (the parts already there
// are kept), publishes it, and deletes the older releases of the catalog.
func (a *App) pushCatalogBackup(ctx context.Context, prov, backup string) error {
	c, ok := a.githubClient(ctx)
	if !ok {
		return errors.New("no GitHub repository connected")
	}
	def, _ := catalogDefOf(prov)
	dir := filepath.Join(a.Cfg.CatalogBackupDir(), prov, backup)
	m, err := readManifest(dir)
	if err != nil {
		return fmt.Errorf("backup %s: %w", backup, err)
	}
	tag := githubTag(prov, backup)
	rels, err := c.Releases(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rels, func(r ghrelease.Release) bool { return r.Tag == tag })
	var rel ghrelease.Release
	if i >= 0 {
		rel = rels[i]
	} else {
		body := fmt.Sprintf("Backup of the %s catalog of arrgo, updated to %s: %d titles. Import it from Settings → Backups, or in the setup.",
			def.Label, time.Unix(m.LastSync, 0).UTC().Format("2006-01-02 15:04 UTC"), itemsOf(m))
		if rel, err = c.CreateRelease(ctx, tag, def.Label+" catalog, "+m.BuiltAt.UTC().Format("2006-01-02"), body, true); err != nil {
			return err
		}
	}
	if !rel.Draft {
		return a.pruneRemoteCatalog(ctx, c, prov, tag)
	}
	files := []prebuilt.Part{}
	files = append(files, m.Parts...)
	st, err := os.Stat(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	files = append(files, prebuilt.Part{Name: "manifest.json", Size: st.Size()}) // last: a release without it is not complete
	var total, done int64
	for _, f := range files {
		total += f.Size
	}
	a.Log.Info("catalog upload started", "provider", prov, "backup", backup, "repo", c.Repo, "size", total)
	for _, f := range files {
		if have, ok := rel.Asset(f.Name); ok && have.Size == f.Size {
			done += f.Size
			continue
		}
		for _, old := range rel.Assets { // a cut or wrong copy of this file
			if old.Name == f.Name {
				if err := c.DeleteAsset(ctx, old); err != nil {
					return err
				}
			}
		}
		if err := a.uploadAsset(ctx, c, rel, prov, filepath.Join(dir, f.Name), f, done, total); err != nil {
			return err
		}
		done += f.Size
	}
	a.setUpload(prov, func(u *catalogUpload) { u.phase, u.done, u.total = "Uploading to GitHub: publishing…", total, total })
	if _, err := c.Publish(ctx, rel); err != nil {
		return err
	}
	if err := a.pruneRemoteCatalog(ctx, c, prov, tag); err != nil {
		a.Log.Warn("older catalog releases not deleted", "provider", prov, "err", err)
	}
	a.Log.Info("catalog uploaded", "provider", prov, "release", tag)
	a.setCatalogGitHubResult(prov, "Uploaded to GitHub "+time.Now().Format("2 Jan 2006 15:04")+": "+views.HumanSize(total)+".")
	return nil
}

// uploadAsset sends one file, again after a failure (catalogUploadTries times).
func (a *App) uploadAsset(ctx context.Context, c *ghrelease.Client, rel ghrelease.Release, prov, path string, f prebuilt.Part, done, total int64) error {
	var err error
	for try := 1; try <= catalogUploadTries; try++ {
		if try > 1 {
			a.Log.Warn("catalog upload: sending the part again", "provider", prov, "part", f.Name, "err", err)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(try-1) * catalogPushRetryWait):
			}
		}
		var in *os.File
		in, err = os.Open(path)
		if err != nil {
			return err
		}
		sent := int64(0)
		body := io.TeeReader(in, countFunc(func(n int64) {
			sent += n
			a.setUpload(prov, func(u *catalogUpload) {
				u.done, u.total = done+sent, total
				u.phase = "Uploading to GitHub: " + views.HumanSize(done+sent) + " of " + views.HumanSize(total)
			})
		}))
		_, err = c.Upload(ctx, rel, f.Name, body, f.Size)
		in.Close()
		if err == nil || ctx.Err() != nil {
			return err
		}
		var ge *ghrelease.Error
		if errors.As(err, &ge) && (ge.Status == 401 || ge.Status == 403 || ge.Status == 404) {
			return err // sending it again will not help
		}
		// A failed upload may leave a broken asset that blocks the name.
		if rels, lerr := c.Releases(ctx); lerr == nil {
			if i := slices.IndexFunc(rels, func(r ghrelease.Release) bool { return r.ID == rel.ID }); i >= 0 {
				for _, old := range rels[i].Assets {
					if old.Name == f.Name {
						_ = c.DeleteAsset(ctx, old)
					}
				}
			}
		}
	}
	return err
}

// pruneRemoteCatalog deletes every release of a catalog but keep (drafts of cut uploads too).
func (a *App) pruneRemoteCatalog(ctx context.Context, c *ghrelease.Client, prov, keep string) error {
	rels, err := c.Releases(ctx)
	if err != nil {
		return err
	}
	for _, r := range rels {
		if r.Tag == keep || !strings.HasPrefix(r.Tag, githubTagPrefix+prov+"-") {
			continue
		}
		if err := c.DeleteRelease(ctx, r); err != nil {
			return err
		}
	}
	return nil
}

func itemsOf(m prebuilt.Manifest) int {
	n := 0
	for _, v := range m.Items {
		n += v
	}
	return n
}

type countFunc func(int64)

func (c countFunc) Write(p []byte) (int, error) { c(int64(len(p))); return len(p), nil }

// restoreRemoteCatalog downloads a catalog's release from GitHub, checks it and installs it.
func (a *App) restoreRemoteCatalog(ctx context.Context, def catalogDef, tag string) (string, error) {
	c, ok := a.githubClient(ctx)
	if !ok {
		return "", errors.New("no GitHub repository connected")
	}
	rels, err := c.Releases(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(rels, func(r ghrelease.Release) bool { return r.Tag == tag && !r.Draft })
	if i < 0 {
		return "", errors.New("the release " + tag + " is not in " + c.Repo + " any more")
	}
	client, base := c.FileClient(rels[i])
	return a.restoreFromParts(ctx, def, client, base, "GitHub", "Importing from GitHub")
}

// restoreFromParts installs a catalog packed in parts (a local backup folder or a GitHub
// release) after checking it, and returns what the message says was imported.
func (a *App) restoreFromParts(ctx context.Context, def catalogDef, client *http.Client, base, where, phase string) (string, error) {
	prov := def.Provider
	m, err := prebuilt.FetchManifest(ctx, client, base)
	if err != nil {
		return "", err
	}
	if m.Provider != prov {
		return "", fmt.Errorf("the backup is of %q", m.Provider)
	}
	migrations, err := store.MigrationFiles("meta")
	if err != nil {
		return "", err
	}
	if !slices.Contains(migrations, m.Schema) {
		return "", fmt.Errorf("the backup was written by a newer arrgo (schema %s): update arrgo", m.Schema)
	}
	// The decompressed copy, then the restore's write-ahead log, each take about its size.
	if free := freeBytes(a.Cfg.MetaDir()); free > 0 && free < 2*m.Size+(256<<20) {
		return "", fmt.Errorf("not enough free space: restoring needs about %s free (%s now)",
			views.HumanSize(2*m.Size), views.HumanSize(free))
	}
	a.Log.Info("catalog restore started", "provider", prov, "from", where)
	tmp := a.Cfg.MetaPath(prov) + ".restore"
	defer func() {
		for _, f := range []string{tmp, tmp + "-wal", tmp + "-shm"} {
			_ = os.Remove(f)
		}
	}()
	err = prebuilt.Download(ctx, client, base, m, tmp, func(done, total int64) {
		a.setCatalogPhase(prov, phase+": "+views.HumanSize(done)+" of "+views.HumanSize(total))
		a.setCatalogProgress(prov, metanode.Progress{Stage: 1, Stages: 1, Label: "restore", Done: done, Total: total})
	})
	if err != nil {
		return "", err
	}
	if err := a.installCatalogDB(ctx, prov, tmp); err != nil {
		return "", err
	}
	if where == "GitHub" {
		return "the GitHub backup of " + m.BuiltAt.Local().Format("2 Jan 2006 15:04"), nil
	}
	return "the backup of " + m.BuiltAt.Local().Format("2 Jan 2006 15:04"), nil
}
