package web

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/indexer/indexpack"
	"github.com/macklus/arrgo/internal/kit/pack"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Settings key of this instance's publisher name.
const settingPublisherName = "pack_publisher_name"

func (s *Server) packRoutes(admin *echo.Group) {
	admin.GET("/packs", s.packsPage)
	admin.POST("/packs/name", s.packName)
	admin.POST("/packs/export", s.packExport)
	admin.POST("/packs/import", s.packImport)
	admin.POST("/packs/:id/approve", s.packApprove)
	admin.POST("/packs/:id/reject", s.packReject)
	admin.POST("/packs/:id/publish", s.packPublish)
	admin.GET("/packs/:id/download", s.packDownload)
	admin.POST("/publishers/trust", s.publisherTrust)
	admin.POST("/packs/feeds", s.packFeeds)
}

func (s *Server) packsPage(c *echo.Context) error {
	ctx := c.Request().Context()
	d := views.PacksData{Enabled: s.B.Packs != nil}
	if s.B.Packs != nil {
		d.PublisherName = s.B.Packs.Publisher()
		d.Fingerprint = pack.Fingerprint(pack.PublicKey(s.B.Packs.Key))
	}
	srcs, _ := s.App.Components(ctx, store.TableSources)
	for _, src := range srcs {
		if src.Type == "telegram" {
			d.Sources = append(d.Sources, src)
		}
	}
	d.Incoming, _ = s.App.Packs(ctx, "incoming", 100)
	d.Outgoing, _ = s.App.Packs(ctx, "outgoing", 100)
	d.Publishers, _ = s.App.Publishers(ctx)
	if s.B.MetaPacks != nil {
		d.Meta = s.B.MetaPacks(ctx)
	}
	return render(c, http.StatusOK, views.Packs(s.settingsPage(c, "Packs"), d))
}

func (s *Server) packName(c *echo.Context) error {
	if err := s.App.SetSetting(c.Request().Context(), settingPublisherName, strings.TrimSpace(c.FormValue("name"))); err != nil {
		return err
	}
	return s.redirect(c, "/settings/packs", "Publisher name saved.")
}

func (s *Server) packExport(c *echo.Context) error {
	if s.B.Packs == nil {
		return s.redirect(c, "/settings/packs", "Packs are not available.")
	}
	ctx := c.Request().Context()
	row, err := s.B.Packs.Export(ctx, formInt(c, "source_id"), formBool(c, "full"))
	if err != nil {
		return s.redirect(c, "/settings/packs", "Export failed: "+err.Error())
	}
	msg := fmt.Sprintf("Exported %d items to %s.", row.Count, filepath.Base(row.File))
	if formBool(c, "publish") {
		if err := s.B.Packs.Publish(ctx, row.ID); err != nil {
			msg += " Publishing to the channel failed: " + err.Error()
		} else {
			msg += " Posted to the channel with #arrgo-index."
		}
	}
	return s.redirect(c, "/settings/packs", msg)
}

func (s *Server) packImport(c *echo.Context) error {
	if s.B.Packs == nil {
		return s.redirect(c, "/settings/packs", "Packs are not available.")
	}
	ctx := c.Request().Context()
	var res indexpack.Result
	var err error
	if u := strings.TrimSpace(c.FormValue("url")); u != "" {
		res, err = s.B.Packs.ImportURL(ctx, u)
	} else {
		fh, ferr := c.FormFile("file")
		if ferr != nil {
			return s.redirect(c, "/settings/packs", "Choose a pack file or give its URL.")
		}
		f, ferr := fh.Open()
		if ferr != nil {
			return ferr
		}
		defer f.Close()
		res, err = s.B.Packs.ImportUpload(ctx, f, fh.Filename)
	}
	if err != nil {
		return s.redirect(c, "/settings/packs", "Import: "+err.Error())
	}
	if res.Pack.Status == "pending" {
		return s.redirect(c, "/settings/packs", "The pack is waiting: "+res.Pack.Error)
	}
	return s.redirect(c, "/settings/packs", fmt.Sprintf("Imported %d items from %s.", res.Imported, res.Pack.Publisher))
}

func (s *Server) packApprove(c *echo.Context) error {
	res, err := s.B.Packs.Approve(c.Request().Context(), paramInt(c, "id"))
	if err != nil {
		return s.redirect(c, "/settings/packs", "Import: "+err.Error())
	}
	return s.redirect(c, "/settings/packs", fmt.Sprintf("Publisher trusted, %d items imported.", res.Imported))
}

func (s *Server) packReject(c *echo.Context) error {
	if err := s.B.Packs.Reject(c.Request().Context(), paramInt(c, "id")); err != nil {
		return err
	}
	return s.redirect(c, "/settings/packs", "Pack rejected.")
}

func (s *Server) packPublish(c *echo.Context) error {
	if err := s.B.Packs.Publish(c.Request().Context(), paramInt(c, "id")); err != nil {
		return s.redirect(c, "/settings/packs", "Publish failed: "+err.Error())
	}
	return s.redirect(c, "/settings/packs", "Posted to the channel with #arrgo-index.")
}

func (s *Server) packDownload(c *echo.Context) error {
	p, err := s.App.Pack(c.Request().Context(), paramInt(c, "id"))
	if err != nil {
		return err
	}
	return sendFile(c, p.File, filepath.Base(p.File))
}

func (s *Server) publisherTrust(c *echo.Context) error {
	ctx := c.Request().Context()
	p, err := s.App.Publisher(ctx, c.FormValue("pubkey"))
	if err != nil {
		return err
	}
	switch t := c.FormValue("trust"); t {
	case indexpack.TrustAsk, indexpack.TrustAuto, indexpack.TrustBlocked:
		p.Trust = t
	default:
		return echo.NewHTTPError(http.StatusBadRequest, "unknown trust")
	}
	if err := s.App.SavePublisher(ctx, p); err != nil {
		return err
	}
	return s.redirect(c, "/settings/packs", "Trust of "+p.Name+" set to "+p.Trust+".")
}

func (s *Server) packFeeds(c *echo.Context) error {
	ctx := c.Request().Context()
	feeds := strings.Join(strings.Fields(c.FormValue("feeds")), "\n")
	if err := s.App.SetSetting(ctx, "meta_feeds", feeds); err != nil {
		return err
	}
	if c.FormValue("sync") != "" && s.B.SyncFeeds != nil {
		n, err := s.B.SyncFeeds(ctx)
		if err != nil {
			return s.redirect(c, "/settings/packs", fmt.Sprintf("Synced %d records, with errors: %v", n, err))
		}
		return s.redirect(c, "/settings/packs", fmt.Sprintf("Synced: %d metadata records applied.", n))
	}
	return s.redirect(c, "/settings/packs", "Feeds saved.")
}
