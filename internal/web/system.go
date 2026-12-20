package web

import (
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
	return render(c, http.StatusOK, views.BackupsPage(s.settingsPage(c, "Backups"), s.B.BackupDir, rows))
}

func (s *Server) backupDownload(c *echo.Context) error {
	name := filepath.Base(c.Param("name"))
	if s.B.BackupDir == "" || !strings.HasPrefix(name, "app-") || !strings.HasSuffix(name, ".db") {
		return echo.ErrNotFound
	}
	return sendFile(c, filepath.Join(s.B.BackupDir, name), name)
}
