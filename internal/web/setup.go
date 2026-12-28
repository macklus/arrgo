package web

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/media/naming"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Access modes and setup steps, kept in the settings table.
const (
	SettingAuthMode  = "auth.mode"  // users | open
	SettingSetupStep = "setup.step" // access | language | github | catalogs | library | done

	// SettingLanguage is the library language (TMDB code, e.g. es-ES; "" = provider default).
	SettingLanguage = "metadata.language"
	// SettingForceLanguage forces folder and file names to that language: all | new.
	SettingForceLanguage = "library.force_language"

	AuthUsers = "users" // a login is required; one administrator, other users are not admins
	AuthOpen  = "open"  // no login: whoever reaches arrgo is the administrator

	stepAccess   = "access"
	stepLanguage = "language"
	stepGitHub   = "github"
	stepCatalogs = "catalogs"
	stepLibrary  = "library"
	stepDone     = "done"
)

// openUser is who browses arrgo when login is off.
var openUser = store.User{ID: 0, Username: "admin", Role: string(auth.RoleAdmin)}

// authMode returns users, open, or "" before the first setup step. Installs from before the
// setup wizard, which have users, require a login.
func (s *Server) authMode(ctx context.Context) string {
	if m := s.App.Setting(ctx, SettingAuthMode, ""); m != "" {
		return m
	}
	if !s.noUsers(ctx) {
		return AuthUsers
	}
	return ""
}

// setupStep is where the setup wizard is.
func (s *Server) setupStep(ctx context.Context) string {
	if st := s.App.Setting(ctx, SettingSetupStep, ""); st != "" {
		return st
	}
	if !s.noUsers(ctx) {
		return stepDone
	}
	return stepAccess
}

func setupPath(step string) string {
	switch step {
	case stepAccess:
		return "/setup"
	case stepLanguage:
		return "/setup/language"
	case stepGitHub:
		return "/setup/github"
	case stepCatalogs:
		return "/setup/catalogs"
	case stepLibrary:
		return "/setup/library"
	}
	return "/"
}

// --- step 1: access ---

func (s *Server) setupForm(c *echo.Context) error {
	if st := s.setupStep(c.Request().Context()); st != stepAccess {
		return c.Redirect(http.StatusSeeOther, setupPath(st))
	}
	return render(c, http.StatusOK, views.SetupAccess(s.page(c, "Welcome to arrgo"), views.SetupAccessForm{RequireLogin: true}))
}

func (s *Server) setupSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if s.setupStep(ctx) != stepAccess {
		return echo.ErrForbidden
	}
	f := views.SetupAccessForm{RequireLogin: formBool(c, "require_login"), Username: strings.TrimSpace(c.FormValue("username"))}
	if !f.RequireLogin {
		if err := s.App.SetSetting(ctx, SettingAuthMode, AuthOpen); err != nil {
			return err
		}
		if err := s.App.SetSetting(ctx, SettingSetupStep, stepLanguage); err != nil {
			return err
		}
		s.Log.Info("setup: open access, no login")
		return c.Redirect(http.StatusSeeOther, setupPath(stepLanguage))
	}
	pw := c.FormValue("password")
	switch {
	case f.Username == "":
		f.Error = "The administrator needs a username."
	case len(pw) < MinPasswordLen:
		f.Error = "The password needs at least 10 characters."
	case pw != c.FormValue("confirm"):
		f.Error = "The passwords do not match."
	}
	if f.Error != "" {
		return render(c, http.StatusUnprocessableEntity, views.SetupAccess(s.page(c, "Welcome to arrgo"), f))
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	id, err := s.App.CreateFirstAdmin(ctx, f.Username, hash)
	if err != nil {
		return echo.ErrForbidden
	}
	if err := s.App.SetSetting(ctx, SettingAuthMode, AuthUsers); err != nil {
		return err
	}
	if err := s.App.SetSetting(ctx, SettingSetupStep, stepLanguage); err != nil {
		return err
	}
	s.Log.Info("setup: administrator created", "user", f.Username)
	return s.startSessionTo(c, id, setupPath(stepLanguage))
}

// --- step 2: library language ---

func (s *Server) setupLanguageForm(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepLanguage); !ok {
		return err
	}
	f := s.languageForm(c.Request().Context())
	f.Force = views.ForceNew
	return render(c, http.StatusOK, views.SetupLanguage(s.page(c, "Library language"), f))
}

func (s *Server) setupLanguageSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if ok, err := s.setupAdmin(c, stepLanguage); !ok {
		return err
	}
	if err := s.saveLanguage(c); err != nil {
		return err
	}
	// Renaming what the library already has is not offered in the setup yet.
	if err := s.App.SetSetting(ctx, SettingForceLanguage, views.ForceNew); err != nil {
		return err
	}
	next := stepGitHub
	if s.catalogs() == nil {
		next = stepCatalogs // nothing to import into
	}
	if err := s.App.SetSetting(ctx, SettingSetupStep, next); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, setupPath(next))
}

// --- step 3: the catalogs kept in the owner's GitHub (optional) ---

func (s *Server) setupGitHubForm(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepGitHub); !ok {
		return err
	}
	cs := s.catalogs()
	if cs == nil {
		return s.setupGitHubDone(c)
	}
	return render(c, http.StatusOK, views.SetupGitHub(s.page(c, "Your catalogs on GitHub"), s.setupGitHubData(c.Request().Context(), cs, "")))
}

// setupGitHubData is the step's page: the form, or what the connected repository holds.
func (s *Server) setupGitHubData(ctx context.Context, cs CatalogService, repo string) views.SetupGitHubForm {
	f := views.SetupGitHubForm{Repo: repo, Pick: map[string]bool{}, Catalog: map[string]views.Catalog{}}
	f.GitHub = cs.GitHubCatalogs(ctx)
	if f.Repo == "" {
		f.Repo = f.GitHub.Repo
	}
	for p := range f.GitHub.Remote {
		f.Pick[p] = true
	}
	info := cs.CatalogInfo(ctx)
	for _, cat := range info.Catalogs {
		f.Catalog[cat.Provider] = cat
	}
	for _, l := range info.Live {
		if l.Catalog != nil {
			f.Catalog[l.Catalog.Provider] = *l.Catalog
		}
	}
	return f
}

func (s *Server) setupGitHubSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if ok, err := s.setupAdmin(c, stepGitHub); !ok {
		return err
	}
	cs := s.catalogs()
	if cs == nil || c.FormValue("skip") != "" {
		return s.setupGitHubDone(c)
	}
	if c.FormValue("connect") != "" {
		if err := cs.ConnectGitHub(ctx, c.FormValue("repo"), c.FormValue("token")); err != nil {
			f := s.setupGitHubData(ctx, cs, c.FormValue("repo"))
			f.GitHub.Connected = false
			f.Error = "Not connected: " + err.Error() + "."
			return render(c, http.StatusUnprocessableEntity, views.SetupGitHub(s.page(c, "Your catalogs on GitHub"), f))
		}
		s.Log.Info("setup: github repository for the catalogs connected")
		return c.Redirect(http.StatusSeeOther, setupPath(stepGitHub))
	}
	for p, rc := range cs.GitHubCatalogs(ctx).Remote {
		if !formBool(c, "import_"+p) {
			continue
		}
		// Turned on first, so the import goes on to bring the catalog up to date with the
		// provider at once instead of at its next scheduled update. The next step shows it
		// ticked; unticking it there turns it off again.
		if err := cs.SaveCatalog(ctx, p, true, nil); err != nil {
			return err
		}
		if err := cs.RestoreCatalogFromGitHub(p, rc.Tag); err != nil {
			s.Log.Warn("setup: catalog not imported from github", "provider", p, "err", err)
			continue
		}
		s.Log.Info("setup: catalog importing from github", "provider", p)
	}
	return s.setupGitHubDone(c)
}

func (s *Server) setupGitHubDone(c *echo.Context) error {
	if err := s.App.SetSetting(c.Request().Context(), SettingSetupStep, stepCatalogs); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, setupPath(stepCatalogs))
}

// languageForm reads the stored language choice.
func (s *Server) languageForm(ctx context.Context) views.LanguageForm {
	return views.LanguageForm{Language: s.App.Setting(ctx, SettingLanguage, ""), Force: s.App.Setting(ctx, SettingForceLanguage, "")}
}

// saveLanguage stores the language fields of a form (setup or Settings → General).
func (s *Server) saveLanguage(c *echo.Context) error {
	ctx := c.Request().Context()
	lang := strings.TrimSpace(c.FormValue("language"))
	known := lang == ""
	for _, l := range views.Languages {
		known = known || l.Code == lang
	}
	if !known {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown language")
	}
	force := c.FormValue("force_language")
	if force != views.ForceAll {
		force = views.ForceNew
	}
	if err := s.App.SetSetting(ctx, SettingLanguage, lang); err != nil {
		return err
	}
	s.lang.Store(lang)
	return s.App.SetSetting(ctx, SettingForceLanguage, force)
}

// --- step 4: local catalogs ---

// setupCatalogsForm offers the local catalogs before the library folders, so the first scan
// identifies the library against them. Without catalogs (tests) the step is skipped.
// setupDefaultCatalogs are ticked in the setup when no catalog is enabled yet.
var setupDefaultCatalogs = []string{"imdb", "musicbrainz", "openlibrary"}

func (s *Server) setupCatalogsForm(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepCatalogs); !ok {
		return err
	}
	cs := s.catalogs()
	if cs == nil {
		return s.setupCatalogsDone(c)
	}
	d := cs.CatalogInfo(c.Request().Context())
	f := views.SetupCatalogsForm{Providers: d, Pick: map[string]bool{}, Prebuilt: map[string]bool{},
		Debug: s.App.DebugLimit(c.Request().Context()) > 0, Progress: s.catalogsWorking(c.Request().Context())}
	any := false
	for _, cat := range d.Catalogs {
		// One imported (or importing) in the step before is ticked: it only needs turning on.
		f.Pick[cat.Provider], f.Prebuilt[cat.Provider] = cat.Enabled || cat.Indexed() || cat.Running, cat.Prebuilt
		any = any || f.Pick[cat.Provider]
	}
	if !any {
		// Movies and series, music and books out of the box: no key needed, and IMDb also
		// enables the shared TMDB key.
		for _, p := range setupDefaultCatalogs {
			f.Pick[p] = true
		}
	}
	return render(c, http.StatusOK, views.SetupCatalogs(s.page(c, "Local catalogs"), f))
}

func (s *Server) setupCatalogsSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if ok, err := s.setupAdmin(c, stepCatalogs); !ok {
		return err
	}
	// Saved first: the catalogs started below read it.
	if err := s.App.SetSetting(ctx, store.SettingDebugLimit, boolText(formBool(c, "debug"))); err != nil {
		return err
	}
	cs := s.catalogs()
	if cs == nil || c.FormValue("skip") != "" {
		return s.setupCatalogsDone(c)
	}
	if k := strings.TrimSpace(c.FormValue("tmdb_api_key")); k != "" {
		if err := s.App.SetSetting(ctx, settingTMDBKey, k); err != nil {
			return err
		}
	}
	d := cs.CatalogInfo(ctx)
	f := views.SetupCatalogsForm{Providers: d, Pick: map[string]bool{}, Prebuilt: map[string]bool{}, Debug: formBool(c, "debug"),
		Progress: s.catalogsWorking(ctx)}
	for _, cat := range d.Catalogs {
		f.Pick[cat.Provider] = formBool(c, "cat_"+cat.Provider)
		f.Prebuilt[cat.Provider] = cat.Prebuilt && formBool(c, "prebuilt_"+cat.Provider)
		if f.Pick[cat.Provider] && cat.NeedsKey && d.TMDBKeySource != "settings" && d.TMDBKeySource != "config" {
			f.Error = "The " + cat.Label + " catalog needs your own TMDB key: enter it, or untick " + cat.Label + "."
		}
	}
	if f.Error != "" {
		return render(c, http.StatusUnprocessableEntity, views.SetupCatalogs(s.page(c, "Local catalogs"), f))
	}
	for _, cat := range d.Catalogs {
		opts := map[string]string{}
		for _, o := range cat.Options {
			v := strings.TrimSpace(c.FormValue("opt_" + cat.Provider + "_" + o.Name))
			if o.Type == "checkbox" {
				v = boolText(v != "")
			}
			opts[o.Name] = v
		}
		if err := cs.SaveCatalog(ctx, cat.Provider, f.Pick[cat.Provider], opts); err != nil {
			return err
		}
	}
	for _, cat := range d.Catalogs {
		if !f.Pick[cat.Provider] || cat.Running {
			continue
		}
		if cat.Indexed() {
			// Imported from GitHub in the step before and finished, but not updated then (its
			// TMDB key was only given now): it is brought up to date before the library scan.
			// Not in debug mode, which would cut the update to a few titles.
			if f.Debug {
				continue
			}
			if err := cs.StartCatalog(cat.Provider); err != nil {
				s.Log.Warn("setup: catalog not updated", "provider", cat.Provider, "err", err)
			} else {
				s.Log.Info("setup: catalog update started", "provider", cat.Provider)
			}
			continue
		}
		start := cs.StartCatalog
		if f.Prebuilt[cat.Provider] {
			start = cs.StartCatalogPrebuilt
		}
		if err := start(cat.Provider); err != nil {
			s.Log.Warn("setup: catalog not started", "provider", cat.Provider, "err", err)
			continue
		}
		s.Log.Info("setup: catalog first indexing started", "provider", cat.Provider)
	}
	return s.setupCatalogsDone(c)
}

func (s *Server) setupCatalogsDone(c *echo.Context) error {
	if err := s.App.SetSetting(c.Request().Context(), SettingSetupStep, stepLibrary); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, setupPath(stepLibrary))
}

// setupProgress refreshes the setup's panel of the catalogs at work (an import from GitHub,
// its update, a first indexing), shown on the steps after the GitHub one.
func (s *Server) setupProgress(c *echo.Context) error {
	ctx := c.Request().Context()
	st := s.setupStep(ctx)
	if st == stepDone || st == stepAccess {
		return c.NoContent(http.StatusNoContent) // nothing more to poll
	}
	if ok, err := s.setupAdmin(c, st); !ok {
		return err
	}
	return render(c, http.StatusOK, views.SetupProgress(s.catalogsWorking(ctx)))
}

// catalogsIndexing lists the catalogs running their first indexing.
func (s *Server) catalogsIndexing(ctx context.Context) []string {
	var out []string
	if cs := s.catalogs(); cs != nil {
		for _, cat := range cs.CatalogInfo(ctx).Catalogs {
			if cat.Running && !cat.Indexed() {
				out = append(out, cat.Label)
			}
		}
	}
	return out
}

// --- step 5: library folders ---

var setupKinds = []struct {
	Kind  core.MediaKind
	Label string
	Hint  string
}{
	{core.KindMovie, "Movies", "Usually one folder per movie"},
	{core.KindTV, "TV", "Usually one folder per series, then seasons"},
	{core.KindMusic, "Music", "Usually artist / album folders"},
	{core.KindBook, "Books", "Usually author / book folders"},
	{core.KindGame, "Games", "Usually platform / game folders"},
}

// setupAdmin lets steps after the first through: anyone in open mode, the administrator with
// a login otherwise.
func (s *Server) setupAdmin(c *echo.Context, step string) (bool, error) {
	ctx := c.Request().Context()
	if s.setupStep(ctx) != step {
		return false, c.Redirect(http.StatusSeeOther, setupPath(s.setupStep(ctx)))
	}
	if s.authMode(ctx) == AuthOpen {
		return true, nil
	}
	u, ok := s.sessionUser(ctx)
	if !ok || u.Role != string(auth.RoleAdmin) {
		return false, c.Redirect(http.StatusSeeOther, "/login")
	}
	return true, nil
}

func (s *Server) setupLibraryForm(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepLibrary); !ok {
		return err
	}
	ctx := c.Request().Context()
	roots, _ := s.App.RootFolders(ctx, "")
	f := views.SetupLibraryForm{Monitor: true, Indexing: s.catalogsIndexing(ctx), Progress: s.catalogsWorking(ctx)}
	for _, k := range setupKinds {
		row := views.SetupFolder{Kind: string(k.Kind), Label: k.Label, Hint: k.Hint, Path: "/data/media/" + kindPaths[k.Kind]}
		for _, r := range roots {
			if r.Kind == k.Kind {
				row.Path = r.Path
				break
			}
		}
		row.Naming = namingRow(k.Kind, s.App.Setting(ctx, naming.SettingKey(k.Kind), ""), row.Path)
		f.Folders = append(f.Folders, row)
	}
	return render(c, http.StatusOK, views.SetupLibrary(s.page(c, "Your library"), f))
}

func (s *Server) setupLibrarySubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if ok, err := s.setupAdmin(c, stepLibrary); !ok {
		return err
	}
	if c.FormValue("skip") == "" {
		roots, _ := s.App.RootFolders(ctx, "")
		profiles, _ := s.App.Profiles(ctx)
		f := views.SetupLibraryForm{Monitor: formBool(c, "monitor"), ScanNow: formBool(c, "scan_now"), Indexing: s.catalogsIndexing(ctx),
			Progress: s.catalogsWorking(ctx)}
		var save []store.RootFolder
		failed := false
		for _, k := range setupKinds {
			row := views.SetupFolder{Kind: string(k.Kind), Label: k.Label, Hint: k.Hint,
				Path: strings.TrimRight(strings.TrimSpace(c.FormValue("path_"+string(k.Kind))), "/")}
			row.Naming = namingRow(k.Kind, c.FormValue("naming_"+string(k.Kind)), row.Path)
			if row.Naming.Error != "" {
				failed = true
			}
			if row.Path != "" {
				r := store.RootFolder{Kind: k.Kind, Path: filepath.Clean(row.Path)}
				if err := r.Writable(); err != nil {
					row.Error, failed = err.Error(), true
				} else {
					row.OK = "Found"
					for _, ex := range roots {
						if ex.Kind == k.Kind {
							r.ID, r.ProfileID = ex.ID, ex.ProfileID // the seeded folder of this kind is replaced
							break
						}
					}
					if r.ProfileID == 0 {
						for _, p := range profiles {
							if p.Kind == string(k.Kind) {
								r.ProfileID = p.ID
								break
							}
						}
					}
					save = append(save, r)
				}
			}
			f.Folders = append(f.Folders, row)
		}
		if failed {
			f.Error = "Fix the folders and names marked below, leave the folders empty, or skip this step."
			return render(c, http.StatusUnprocessableEntity, views.SetupLibrary(s.page(c, "Your library"), f))
		}
		for _, r := range save {
			if _, err := s.App.SaveRootFolder(ctx, r); err != nil {
				return err
			}
		}
		names := make([]views.NamingRow, len(f.Folders))
		for i, r := range f.Folders {
			names[i] = r.Naming
		}
		if err := s.saveNaming(ctx, names); err != nil {
			return err
		}
		if err := s.App.SetSetting(ctx, "scan.monitor_found", boolText(f.Monitor)); err != nil {
			return err
		}
		if s.B != nil && s.B.AfterSetup != nil && len(save) > 0 && f.ScanNow {
			go s.B.AfterSetup(context.WithoutCancel(ctx))
			msg := "Setup complete: your library folders are being scanned (see Settings → Library tools)."
			if idx := s.catalogsIndexing(ctx); len(idx) > 0 {
				msg = "Setup complete. " + strings.Join(idx, ", ") + " still indexing: the folders of the kinds they cover are scanned when they finish (see Settings → Metadata providers); the others are being scanned now."
			}
			if s.languageForm(ctx).Force == views.ForceAll {
				msg += " Existing files are then renamed to the library language: refresh Plex or Jellyfin once it ends."
			}
			s.flash(c, msg)
		}
	}
	if err := s.App.SetSetting(ctx, SettingSetupStep, stepDone); err != nil {
		return err
	}
	s.Log.Info("setup finished")
	return c.Redirect(http.StatusSeeOther, "/")
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
