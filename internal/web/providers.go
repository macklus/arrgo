package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/web/views"
)

// CatalogService is what the Media providers tab needs: the local catalogs.
type CatalogService interface {
	CatalogInfo(ctx context.Context) views.Providers
	SaveCatalog(ctx context.Context, prov string, enabled bool, opts map[string]string) error
	StartCatalog(prov string) error
	StartCatalogPrebuilt(prov string) error
}

func (s *Server) providerRoutes(admin *echo.Group) {
	admin.GET("/providers", s.providersPage)
	admin.POST("/providers/tmdb-key", s.providersTMDBKey)
	admin.POST("/providers/:prov", s.providersSave)
	admin.POST("/providers/:prov/start", s.providersStart)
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
	return render(c, http.StatusOK, views.ProvidersPage(s.settingsPage(c, "Media providers"), d))
}

func (s *Server) providersSave(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	ctx := c.Request().Context()
	prov := c.Param("prov")
	opts := map[string]string{}
	for _, cat := range cs.CatalogInfo(ctx).Catalogs {
		if cat.Provider != prov {
			continue
		}
		for _, o := range cat.Options {
			v := strings.TrimSpace(c.FormValue("opt_" + o.Name))
			if o.Type == "checkbox" {
				v = boolText(v != "")
			}
			opts[o.Name] = v
		}
	}
	if err := cs.SaveCatalog(ctx, prov, formBool(c, "enabled"), opts); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return s.redirect(c, "/settings/providers#catalog-"+prov, "Saved.")
}

func (s *Server) providersStart(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	prov := c.Param("prov")
	if err := cs.StartCatalog(prov); err != nil {
		return s.redirect(c, "/settings/providers#catalog-"+prov, "Not started: "+err.Error())
	}
	s.Log.Info("catalog indexing started", "provider", prov, "by", currentUser(c).Username)
	return s.redirect(c, "/settings/providers#catalog-"+prov, "Indexing started in the background.")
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
		return s.redirect(c, "/settings/providers#catalog-"+prov, "Not started: "+err.Error())
	}
	s.Log.Info("prebuilt catalog download started", "provider", prov, "by", currentUser(c).Username)
	return s.redirect(c, "/settings/providers#catalog-"+prov, "Downloading the prebuilt catalog in the background.")
}

func (s *Server) providersStatus(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	for _, cat := range cs.CatalogInfo(c.Request().Context()).Catalogs {
		if cat.Provider == c.Param("prov") {
			return render(c, http.StatusOK, views.CatalogStatus(s.page(c, ""), cat))
		}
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
		return s.redirect(c, "/settings/providers#tmdb-key", "Your TMDB key was removed.")
	}
	if k := strings.TrimSpace(c.FormValue("tmdb_api_key")); k != "" {
		if err := s.App.SetSetting(ctx, settingTMDBKey, k); err != nil {
			return err
		}
	}
	return s.redirect(c, "/settings/providers#tmdb-key", "TMDB key saved.")
}
