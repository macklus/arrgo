package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/kit/health"
	"github.com/macklus/arrgo/internal/web/views"
)

var started = time.Now()

func (s *Server) systemRoutes(admin *echo.Group, api *echo.Group) {
	admin.GET("/health", s.healthPage)
	admin.POST("/health", s.healthRun)
	admin.GET("/backups", s.backupsPage)
	admin.GET("/backups/:name", s.backupDownload)
	admin.POST("/backups/catalogs/auto", s.catalogBackupAuto)
	admin.POST("/backups/catalogs/:prov", s.catalogBackup)
	admin.POST("/backups/catalogs/:prov/restore", s.catalogRestore)
	admin.POST("/backups/catalogs/:prov/upload", s.catalogUpload)
	admin.POST("/backups/catalogs/:prov/github-restore", s.catalogGitHubRestore)
	admin.POST("/backups/github", s.githubConnect)
	admin.POST("/backups/github/disconnect", s.githubDisconnect)
	admin.POST("/backups/github/nightly", s.githubNightly)
	api.GET("/system/status", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]any{"version": s.Version, "started_at": started.UTC().Format(time.RFC3339),
			"uptime_seconds": int(time.Since(started).Seconds())})
	})
	api.GET("/system/health", func(c *echo.Context) error {
		var res []health.Check
		if s.B.Health != nil {
			res, _ = s.B.Health.Last()
		}
		if res == nil {
			res = []health.Check{}
		}
		return c.JSON(http.StatusOK, res)
	}, apiRole(auth.RoleAdmin))
	api.POST("/system/backup", func(c *echo.Context) error {
		if s.B.Backup == nil {
			return echo.NewHTTPError(http.StatusServiceUnavailable, "backups not available")
		}
		dst, err := s.B.Backup(c.Request().Context())
		if err != nil {
			return err
		}
		return c.JSON(http.StatusOK, map[string]string{"path": dst})
	}, apiRole(auth.RoleAdmin))
}

func (s *Server) healthPage(c *echo.Context) error {
	var res []health.Check
	var at time.Time
	if s.B.Health != nil {
		res, at = s.B.Health.Last()
	}
	return render(c, http.StatusOK, views.HealthPage(s.settingsPage(c, "Health"), res, at))
}

func (s *Server) healthRun(c *echo.Context) error {
	if s.B.Health != nil {
		s.B.Health.Run(c.Request().Context())
	}
	return s.redirect(c, "/settings/health", "Checks finished.")
}

func (s *Server) backupsPage(c *echo.Context) error {
	var rows []views.BackupRow
	if s.B.BackupDir != "" {
		entries, _ := os.ReadDir(s.B.BackupDir)
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".db") {
				continue
			}
			if info, err := e.Info(); err == nil {
				rows = append(rows, views.BackupRow{Name: e.Name(), Size: info.Size(), At: info.ModTime()})
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name > rows[j].Name })
	var cb views.CatalogBackups
	if cs := s.catalogs(); cs != nil {
		cb = cs.CatalogBackups(c.Request().Context())
	}
	return render(c, http.StatusOK, views.BackupsPage(s.settingsPage(c, "Backups"), s.B.BackupDir, rows, cb))
}

const catalogBackupsBack = "/settings/backups#catalog-backups"

// catalogBackup starts a backup of a local catalog.
func (s *Server) catalogBackup(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	if err := cs.BackUpCatalog(c.Param("prov")); err != nil {
		return s.redirect(c, catalogBackupsBack, "Cannot back up: "+err.Error()+".")
	}
	s.Log.Info("catalog backup asked", "provider", c.Param("prov"), "by", currentUser(c).Username)
	return s.redirect(c, catalogBackupsBack, "Backing up in the background: the home page shows its progress.")
}

// catalogRestore replaces a local catalog with one of its backups.
func (s *Server) catalogRestore(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	if err := cs.RestoreCatalog(c.Param("prov"), c.FormValue("name")); err != nil {
		return s.redirect(c, catalogBackupsBack, "Cannot import: "+err.Error()+".")
	}
	s.Log.Info("catalog restore asked", "provider", c.Param("prov"), "backup", c.FormValue("name"), "by", currentUser(c).Username)
	return s.redirect(c, catalogBackupsBack, "Importing in the background; your settings do not change. The home page shows its progress.")
}

const githubBack = "/settings/backups#catalog-github"

// githubConnect stores the GitHub repository of the catalogs after checking it.
func (s *Server) githubConnect(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	if err := cs.ConnectGitHub(c.Request().Context(), c.FormValue("repo"), c.FormValue("token")); err != nil {
		return s.redirect(c, githubBack, "Not connected: "+err.Error()+".")
	}
	s.Log.Info("github repository for the catalogs set", "by", currentUser(c).Username)
	return s.redirect(c, githubBack, "Connected: the catalogs are uploaded after their updates, at most once a week.")
}

func (s *Server) githubDisconnect(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	if err := cs.DisconnectGitHub(c.Request().Context()); err != nil {
		return err
	}
	return s.redirect(c, githubBack, "Disconnected: what was uploaded stays in GitHub.")
}

// githubNightly sets the time of the nightly update from the daily worker, and updates now
// when asked.
func (s *Server) githubNightly(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	ctx := c.Request().Context()
	if err := cs.SetGitHubNightly(ctx, c.FormValue("nightly")); err != nil {
		return s.redirect(c, githubBack, "Not saved: "+err.Error()+".")
	}
	s.Log.Info("nightly update from github set", "at", c.FormValue("nightly"), "by", currentUser(c).Username)
	if c.FormValue("now") == "" {
		if c.FormValue("nightly") == "" {
			return s.redirect(c, githubBack, "Saved: the nightly update from GitHub is off.")
		}
		return s.redirect(c, githubBack, "Saved: IMDb and TMDB are updated from GitHub every night.")
	}
	n, err := cs.UpdateFromWorker(ctx)
	if err != nil {
		return s.redirect(c, githubBack, "Saved, but not updated: "+err.Error()+".")
	}
	return s.redirect(c, githubBack, fmt.Sprintf("Saved. Updating %d catalogs from GitHub in the background: the home page shows the progress.", n))
}

// catalogUpload uploads the newest backup of a catalog to GitHub.
func (s *Server) catalogUpload(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	if err := cs.UploadCatalog(c.Param("prov")); err != nil {
		return s.redirect(c, catalogBackupsBack, "Cannot upload: "+err.Error()+".")
	}
	s.Log.Info("catalog upload asked", "provider", c.Param("prov"), "by", currentUser(c).Username)
	return s.redirect(c, catalogBackupsBack, "Uploading to GitHub in the background (after the backup running now, if any): this page and the home page show its progress.")
}

// catalogGitHubRestore replaces a local catalog with its backup in GitHub.
func (s *Server) catalogGitHubRestore(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	if err := cs.RestoreCatalogFromGitHub(c.Param("prov"), c.FormValue("name")); err != nil {
		return s.redirect(c, catalogBackupsBack, "Cannot import: "+err.Error()+".")
	}
	s.Log.Info("catalog import from github asked", "provider", c.Param("prov"), "by", currentUser(c).Username)
	return s.redirect(c, catalogBackupsBack, "Importing from GitHub in the background; your settings do not change. The home page shows its progress.")
}

func (s *Server) catalogBackupAuto(c *echo.Context) error {
	cs := s.catalogs()
	if cs == nil {
		return echo.ErrNotFound
	}
	on := formBool(c, "auto")
	if err := cs.SetCatalogBackupAuto(c.Request().Context(), on); err != nil {
		return err
	}
	return s.redirect(c, catalogBackupsBack, ifText(on, "Catalogs are backed up after their updates, at most once a week.", "Automatic catalog backups are off."))
}

func (s *Server) backupDownload(c *echo.Context) error {
	name := filepath.Base(c.Param("name"))
	if s.B.BackupDir == "" || !strings.HasPrefix(name, "app-") || !strings.HasSuffix(name, ".db") {
		return echo.ErrNotFound
	}
	return sendFile(c, filepath.Join(s.B.BackupDir, name), name)
}
