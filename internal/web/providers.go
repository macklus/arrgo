package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/web/views"
)

// CatalogService is what the Metadata providers tab needs: the local catalogs.
type CatalogService interface {
	CatalogInfo(ctx context.Context) views.Providers
	// CatalogActivity lists only the catalogs running or waiting their turn (the home page).
	CatalogActivity(ctx context.Context) []views.Catalog
	// Backups of the local catalogs (Settings → Backups).
	CatalogBackups(ctx context.Context) views.CatalogBackups
	BackUpCatalog(prov string) error
	RestoreCatalog(prov, name string) error
	SetCatalogBackupAuto(ctx context.Context, on bool) error
	// The owner's GitHub repository holding the catalogs' backups.
	ConnectGitHub(ctx context.Context, repo, token string) error
	DisconnectGitHub(ctx context.Context) error
	GitHubCatalogs(ctx context.Context) views.GitHubCatalogs
	UploadCatalog(prov string) error
	RestoreCatalogFromGitHub(prov, tag string) error
	// With a repository connected the catalogs come from it: the nightly time ("" = 05:00)
	// and an update of them all now.
	SetGitHubNightly(ctx context.Context, clock string) error
	UpdateFromGitHub(ctx context.Context) (int, error)
	SaveCatalog(ctx context.Context, prov string, enabled bool, opts map[string]string) error
	StartCatalog(prov string) error
	StartCatalogPrebuilt(prov string) error
	// SkipCatalog stops a catalog's indexing or update, running or waiting its turn.
	SkipCatalog(prov string) error
	// SaveLive switches a live provider on or off and stores its fields (nil keeps them).
	SaveLive(ctx context.Context, prov string, enabled bool, fields map[string]string) error
}

func (s *Server) providerRoutes(admin *echo.Group) {
	admin.GET("/providers", s.providersPage)
	admin.POST("/providers/tmdb-key", s.providersTMDBKey)
	admin.POST("/providers/:prov", s.providersSave)
	admin.POST("/providers/:prov/connect", s.providersConnect)
	admin.POST("/providers/:prov/disconnect", s.providersDisconnect)
	admin.POST("/providers/:prov/start", s.providersStart)
	admin.POST("/providers/:prov/skip", s.providersSkip)
	admin.POST("/providers/:prov/local", s.providersLocal)
	admin.POST("/providers/:prov/prebuilt", s.providersPrebuilt)
	admin.GET("/providers/:prov/status", s.providersStatus)
}

func (s *Server) catalogs() CatalogService {
	if s.B == nil {
		return nil
	}
	return s.B.Catalogs
}

func (s *Server) providersPage(c *echo.Context) error {
	var d views.Providers
	if cs := s.catalogs(); cs != nil {
		d = cs.CatalogInfo(c.Request().Context())
	}
	for _, cat := range d.Catalogs {
		if cat.Provider == c.QueryParam("p") {
			d.Selected = cat.Provider
		}
	}
	if l, ok := d.LiveByName(c.QueryParam("p")); ok {
		d.Selected = l.Name
	}
	return render(c, http.StatusOK, views.ProvidersPage(s.settingsPage(c, "Metadata providers"), d))
}

// providerPanel is where the forms of a provider return to.
func providerPanel(prov string) string { return "/settings/providers?p=" + prov + "#provider-panel" }

// catalogOpts reads the options of a provider's catalog from the form.
func catalogOpts(c *echo.Context, cat views.Catalog) map[string]string {
	opts := map[string]string{}
	for _, o := range cat.Options {
		v := strings.TrimSpace(c.FormValue("opt_" + o.Name))
		if o.Type == "checkbox" {
			v = boolText(v != "")
		}
		opts[o.Name] = v
	}
	return opts
}

// providersConnect connects a provider in one step: TMDB stores the key (and optionally
// downloads its catalog); the others turn their catalog on and start its first indexing,
// from the prebuilt catalog when asked.
func (s *Server) providersConnect(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	ctx := c.Request().Context()
	prov := c.Param("prov")
	if l, ok := cs.CatalogInfo(ctx).LiveByName(prov); ok {
		return s.liveSave(c, cs, l, true)
	}
	var cat views.Catalog
	found := false
	for _, x := range cs.CatalogInfo(ctx).Catalogs {
		if x.Provider == prov {
			cat, found = x, true
		}
	}
	if !found {
		return echo.ErrNotFound
	}
	back := providerPanel(prov)
	if prov == "tmdb" {
		if k := strings.TrimSpace(c.FormValue("tmdb_api_key")); k != "" {
			if err := s.App.SetSetting(ctx, settingTMDBKey, k); err != nil {
				return err
			}
		}
		if cs.CatalogInfo(ctx).TMDBKeySource == "" {
			return s.redirect(c, back, "Enter your TMDB key to connect TMDB.")
		}
		if !formBool(c, "catalog") {
			s.Log.Info("provider connected", "provider", prov, "by", currentUser(c).Username)
			return s.redirect(c, back, "TMDB connected: it is asked live for each search.")
		}
	}
	if err := cs.SaveCatalog(ctx, prov, true, catalogOpts(c, cat)); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	if cat.Indexed() || cat.Running {
		return s.redirect(c, back, cat.Label+" connected again: its catalog is updated by itself.")
	}
	if cat.FromGitHub {
		if err := cs.StartCatalog(prov); err != nil {
			return s.redirect(c, back, cat.Label+" connected, but its catalog did not start: "+err.Error())
		}
		s.Log.Info("provider connected", "provider", prov, "catalog", "github", "by", currentUser(c).Username)
		return s.redirect(c, back, cat.Label+" connected: its catalog is downloaded from your GitHub repository in the background (it is not indexed here).")
	}
	start, what := cs.StartCatalog, "indexing"
	if cat.Prebuilt && formBool(c, "prebuilt") {
		start, what = cs.StartCatalogPrebuilt, "download"
	}
	if err := start(prov); err != nil {
		return s.redirect(c, back, cat.Label+" connected, but its catalog did not start: "+err.Error())
	}
	s.Log.Info("provider connected", "provider", prov, "catalog", what, "by", currentUser(c).Username)
	return s.redirect(c, back, cat.Label+" connected: its catalog "+what+" runs in the background.")
}

// providersDisconnect turns a provider's catalog off; its data stays on disk.
func (s *Server) providersDisconnect(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	prov := c.Param("prov")
	if _, ok := cs.CatalogInfo(c.Request().Context()).LiveByName(prov); ok {
		if err := cs.SaveLive(c.Request().Context(), prov, false, nil); err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, err.Error())
		}
		s.Log.Info("provider disconnected", "provider", prov, "by", currentUser(c).Username)
		return s.redirect(c, providerPanel(prov), "Disconnected.")
	}
	if err := cs.SaveCatalog(c.Request().Context(), prov, false, nil); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	s.Log.Info("provider disconnected", "provider", prov, "by", currentUser(c).Username)
	return s.redirect(c, providerPanel(prov), "Disconnected.")
}

func (s *Server) providersSave(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	ctx := c.Request().Context()
	prov := c.Param("prov")
	if l, ok := cs.CatalogInfo(ctx).LiveByName(prov); ok {
		return s.liveSave(c, cs, l, l.Enabled)
	}
	opts := map[string]string{}
	for _, cat := range cs.CatalogInfo(ctx).Catalogs {
		if cat.Provider == prov {
			opts = catalogOpts(c, cat)
		}
	}
	if err := cs.SaveCatalog(ctx, prov, formBool(c, "enabled"), opts); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return s.redirect(c, providerPanel(prov), "Saved.")
}

func (s *Server) providersStart(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	prov := c.Param("prov")
	if err := cs.StartCatalog(prov); err != nil {
		return s.redirect(c, providerPanel(prov), "Not started: "+err.Error())
	}
	if cs.GitHubCatalogs(c.Request().Context()).Connected {
		s.Log.Info("catalog download from github started", "provider", prov, "by", currentUser(c).Username)
		return s.redirect(c, providerPanel(prov), "Downloading it from your GitHub repository in the background.")
	}
	s.Log.Info("catalog indexing started", "provider", prov, "by", currentUser(c).Username)
	return s.redirect(c, providerPanel(prov), "Indexing started in the background.")
}

// providersSkip stops a catalog's indexing or update, from the home page or its panel.
func (s *Server) providersSkip(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	prov := c.Param("prov")
	back := providerPanel(prov)
	if c.FormValue("back") == "/" {
		back = "/"
	}
	if err := cs.SkipCatalog(prov); err != nil {
		return s.redirect(c, back, "Not skipped: "+err.Error()+".")
	}
	s.Log.Info("catalog run skipped", "provider", prov, "by", currentUser(c).Username)
	return s.redirect(c, back, "Skipped: it stopped and keeps what it stored so far.")
}

// providersPrebuilt enables a catalog and installs its prebuilt database.
func (s *Server) providersPrebuilt(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	ctx := c.Request().Context()
	prov := c.Param("prov")
	if err := cs.SaveCatalog(ctx, prov, true, nil); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	if err := cs.StartCatalogPrebuilt(prov); err != nil {
		return s.redirect(c, providerPanel(prov), "Not started: "+err.Error())
	}
	s.Log.Info("prebuilt catalog download started", "provider", prov, "by", currentUser(c).Username)
	return s.redirect(c, providerPanel(prov), "Downloading the prebuilt catalog in the background.")
}

func (s *Server) providersStatus(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	d := cs.CatalogInfo(c.Request().Context())
	for _, cat := range d.Catalogs {
		if cat.Provider == c.Param("prov") {
			return render(c, http.StatusOK, views.CatalogStatus(s.page(c, ""), cat))
		}
	}
	if cat, ok := d.LocalCopy(c.Param("prov")); ok {
		return render(c, http.StatusOK, views.CatalogStatus(s.page(c, ""), cat))
	}
	return echo.ErrNotFound
}

// providersTMDBKey stores or removes the user's own TMDB key.
func (s *Server) providersTMDBKey(c *echo.Context) error {
	ctx := c.Request().Context()
	if formBool(c, "clear_tmdb") {
		if err := s.App.SetSetting(ctx, settingTMDBKey, ""); err != nil {
			return err
		}
		return s.redirect(c, providerPanel("tmdb"), "Your TMDB key was removed.")
	}
	if k := strings.TrimSpace(c.FormValue("tmdb_api_key")); k != "" {
		if err := s.App.SetSetting(ctx, settingTMDBKey, k); err != nil {
			return err
		}
	}
	return s.redirect(c, providerPanel("tmdb"), "TMDB key saved.")
}

// liveSave stores a live provider's fields from its panel and switches it on or keeps its
// state. An empty secret keeps the saved one; "clear_<field>" removes it.
func (s *Server) liveSave(c *echo.Context, cs CatalogService, l views.LiveProvider, enabled bool) error {
	ctx := c.Request().Context()
	fields := map[string]string{}
	for _, f := range l.Fields {
		v := strings.TrimSpace(c.FormValue("f_" + f.Name))
		switch {
		case formBool(c, "clear_"+f.Name):
			fields[f.Name] = ""
		case f.Secret && v == "":
			// keep the saved secret
		default:
			fields[f.Name] = v
		}
	}
	if err := cs.SaveLive(ctx, l.Name, enabled, fields); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	back := providerPanel(l.Name)
	now, _ := cs.CatalogInfo(ctx).LiveByName(l.Name)
	switch {
	case !enabled:
		return s.redirect(c, back, "Saved.")
	case now.Missing != "":
		return s.redirect(c, back, l.Label+" needs "+now.Missing+".")
	case !l.Enabled:
		s.Log.Info("provider connected", "provider", l.Name, "by", currentUser(c).Username)
		return s.redirect(c, back, l.Label+" connected.")
	}
	return s.redirect(c, back, "Saved.")
}

// providersLocal turns a live provider's local copy on (indexing it if it never was) or off.
func (s *Server) providersLocal(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	ctx := c.Request().Context()
	prov := c.Param("prov")
	cat, ok := cs.CatalogInfo(ctx).LocalCopy(prov)
	if !ok {
		return echo.ErrNotFound
	}
	on := formBool(c, "enabled")
	if err := cs.SaveCatalog(ctx, prov, on, nil); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	if !on {
		return s.redirect(c, providerPanel(prov), "Local copy turned off: searches ask "+cat.Label+" live.")
	}
	if !cat.Indexed() {
		if err := cs.StartCatalog(prov); err != nil {
			return s.redirect(c, providerPanel(prov), "Local copy on, but it did not start: "+err.Error())
		}
		return s.redirect(c, providerPanel(prov), "Local copy on: it is being copied in the background.")
	}
	return s.redirect(c, providerPanel(prov), "Local copy on.")
}
