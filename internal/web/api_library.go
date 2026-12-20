package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
)

func (s *Server) apiLibraryRoutes(g *echo.Group) {
	user := g.Group("", apiRole(auth.RoleUser))
	admin := g.Group("", apiRole(auth.RoleAdmin))
	for kind, seg := range kindPaths {
		k := kind
		g.GET("/"+seg, func(c *echo.Context) error { return s.apiList(c, k) })
		g.GET("/"+seg+"/:id", func(c *echo.Context) error { return s.apiGet(c, k) })
		admin.POST("/"+seg, func(c *echo.Context) error { return s.apiAdd(c, k) })
		admin.DELETE("/"+seg+"/:id", func(c *echo.Context) error { return s.apiDelete(c, k) })
	}
	user.GET("/lookup", s.apiLookup)
	user.POST("/command/search", s.apiSearch)
	g.GET("/queue", s.apiQueue)
	g.GET("/wanted", s.apiWanted)
	g.GET("/history", s.apiHistory)
	g.GET("/blocklist", s.apiBlocklist)
	admin.DELETE("/queue/:id", func(c *echo.Context) error {
		if err := s.B.Engine.Cancel(c.Request().Context(), paramInt(c, "id"), c.QueryParam("blocklist") == "true"); err != nil {
			return badRequest(err)
		}
		return c.NoContent(http.StatusNoContent)
	})
}

type apiEntity struct {
	ID        int64             `json:"id"`
	Kind      core.MediaKind    `json:"kind"`
	ParentID  int64             `json:"parent_id,omitempty"`
	Title     string            `json:"title"`
	Year      int               `json:"year,omitempty"`
	Season    int               `json:"season,omitempty"`
	Episode   int               `json:"episode,omitempty"`
	Overview  string            `json:"overview,omitempty"`
	IDs       map[string]string `json:"ids"`
	Images    map[string]string `json:"images,omitempty"`
	Extra     map[string]string `json:"extra,omitempty"`
	Monitored bool              `json:"monitored"`
	ProfileID int64             `json:"profile_id,omitempty"`
	RootID    int64             `json:"root_id,omitempty"`
	Path      string            `json:"path,omitempty"`
	HasFile   bool              `json:"has_file"`
	Quality   string            `json:"quality,omitempty"`
	Status    string            `json:"status,omitempty"`
	Children  []apiEntity       `json:"children,omitempty"`
}

func (s *Server) toAPI(ctx context.Context, e core.Entity) apiEntity {
	r := s.entityRow(ctx, e)
	return apiEntity{ID: e.ID, Kind: e.Kind, ParentID: e.ParentID, Title: e.Title, Year: e.Year, Season: e.Season, Episode: e.Episode,
		Overview: e.Overview, IDs: e.IDs, Images: e.ImageRefs, Extra: e.Extra, Monitored: e.Monitored, ProfileID: e.ProfileID,
		RootID: e.RootID, Path: e.Path, HasFile: r.HasFile, Quality: r.Quality, Status: r.Status}
}

func (s *Server) apiList(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	ents, err := s.App.Entities(ctx, store.EntityFilter{Kind: k, ParentID: -1, Search: c.QueryParam("q")})
	if err != nil {
		return err
	}
	out := make([]apiEntity, 0, len(ents))
	for _, e := range ents {
		out = append(out, s.toAPI(ctx, e))
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiGet(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	out := s.toAPI(ctx, e)
	if k == core.KindTV {
		kids, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: e.ID})
		for _, ch := range kids {
			out.Children = append(out.Children, s.toAPI(ctx, ch))
		}
	}
	return c.JSON(http.StatusOK, out)
}

type apiAddReq struct {
	Key             string            `json:"key"` // provider id from /lookup, e.g. "tmdb:438631"
	Title           string            `json:"title"`
	Year            int               `json:"year"`
	IDs             map[string]string `json:"ids"`
	Extra           map[string]string `json:"extra"`
	RootID          int64             `json:"root_id"`
	ProfileID       int64             `json:"profile_id"`
	Monitored       *bool             `json:"monitored"`
	Search          bool              `json:"search"`
	MinAvailability string            `json:"min_availability"`
	Monitor         string            `json:"monitor"`
	SeriesType      string            `json:"series_type"`
}

func (s *Server) apiAdd(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	var req apiAddReq
	if err := c.Bind(&req); err != nil {
		return badRequest(err)
	}
	ent, err := s.resolveAdd(ctx, k, req)
	if err != nil {
		return badRequest(err)
	}
	id, err := s.B.Engine.Add(ctx, ent, req.Search)
	if err != nil {
		return badRequest(err)
	}
	e, _ := s.App.Entity(ctx, id)
	return c.JSON(http.StatusCreated, s.toAPI(ctx, e))
}

// resolveAdd turns an add request into an entity (metadata lookup or manual fields).
func (s *Server) resolveAdd(ctx context.Context, k core.MediaKind, req apiAddReq) (core.Entity, error) {
	var ent core.Entity
	if req.Key != "" {
		prov, id, ok := strings.Cut(req.Key, ":")
		if !ok {
			return ent, errors.New("key must look like tmdb:438631")
		}
		if _, err := s.App.EntityByProviderID(ctx, k, prov, id); err == nil {
			return ent, errors.New("already in the library")
		}
		if s.B.Meta == nil {
			return ent, errors.New("no metadata provider")
		}
		got, err := s.B.Meta.Get(ctx, k, catalog.GetID(req.Key))
		if err != nil {
			return ent, err
		}
		ent = *got
	} else {
		if strings.TrimSpace(req.Title) == "" {
			return ent, errors.New("key or title is required")
		}
		ent = core.Entity{Title: strings.TrimSpace(req.Title), Year: req.Year, IDs: req.IDs, Extra: req.Extra}
	}
	if ent.IDs == nil {
		ent.IDs = map[string]string{}
	}
	if ent.Extra == nil {
		ent.Extra = map[string]string{}
	}
	ent.Kind, ent.RootID, ent.ProfileID = k, req.RootID, req.ProfileID
	ent.Monitored = req.Monitored == nil || *req.Monitored
	if req.MinAvailability != "" {
		ent.Extra["min_availability"] = req.MinAvailability
	}
	if req.SeriesType != "" {
		ent.Extra["series_type"] = req.SeriesType
	}
	if req.Monitor != "" {
		ent.Extra["monitor"] = req.Monitor
		applyMonitorOption(&ent, req.Monitor)
	} else if k == core.KindTV {
		applyMonitorOption(&ent, "all")
	}
	if ent.RootID == 0 {
		roots, _ := s.App.RootFolders(ctx, k)
		if len(roots) == 0 {
			return ent, errors.New("no root folder for " + string(k))
		}
		ent.RootID = roots[0].ID
	}
	return ent, nil
}

func (s *Server) apiDelete(c *echo.Context, k core.MediaKind) error {
	ctx := c.Request().Context()
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	jobs, _ := s.App.JobsForEntity(ctx, e.ID)
	for _, j := range jobs {
		_ = s.B.Engine.Cancel(ctx, j.ID, false)
	}
	if err := s.App.DeleteEntity(ctx, e.ID); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

func (s *Server) apiLookup(c *echo.Context) error {
	if s.B.Meta == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "no metadata provider")
	}
	k := core.MediaKind(c.QueryParamOr("kind", "movie"))
	res, err := s.B.Meta.Lookup(c.Request().Context(), core.Query{Kind: k, Text: c.QueryParam("term")})
	if err != nil {
		return echo.NewHTTPError(http.StatusBadGateway, err.Error())
	}
	out := make([]map[string]any, 0, len(res))
	for _, e := range res {
		out = append(out, map[string]any{"key": lookupKey(e), "title": e.Title, "year": e.Year, "overview": e.Overview, "ids": e.IDs, "images": e.ImageRefs, "extra": e.Extra})
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiSearch(c *echo.Context) error {
	var req struct {
		EntityID int64 `json:"entity_id"`
	}
	if err := c.Bind(&req); err != nil || req.EntityID == 0 {
		return badRequest(errors.New("entity_id is required"))
	}
	if err := s.B.Engine.SearchEntity(c.Request().Context(), req.EntityID, true); err != nil {
		return echo.NewHTTPError(http.StatusBadGateway, err.Error())
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "searched"})
}

type apiJob struct {
	ID       int64   `json:"id"`
	EntityID int64   `json:"entity_id"`
	Title    string  `json:"title"`
	State    string  `json:"state"`
	Release  string  `json:"release,omitempty"`
	Quality  string  `json:"quality,omitempty"`
	Client   string  `json:"client,omitempty"`
	Progress float64 `json:"progress"`
	Message  string  `json:"message,omitempty"`
	Updated  int64   `json:"updated_at"`
}

func (s *Server) jobsJSON(c *echo.Context, states ...core.JobState) error {
	ctx := c.Request().Context()
	jobs, err := s.App.Jobs(ctx, 500, states...)
	if err != nil {
		return err
	}
	out := make([]apiJob, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, apiJob{ID: j.ID, EntityID: j.EntityID, Title: s.jobTitle(ctx, j), State: string(j.State), Release: j.Release.Title,
			Quality: j.Release.Parsed.Quality, Client: j.Client, Progress: j.Progress, Message: j.Error, Updated: j.UpdatedAt.Unix()})
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiQueue(c *echo.Context) error {
	return s.jobsJSON(c, core.StateSearching, core.StateGrabbed, core.StateDownloading, core.StateDownloaded,
		core.StateVerifying, core.StateUnpacking, core.StateImporting)
}

func (s *Server) apiWanted(c *echo.Context) error { return s.jobsJSON(c, core.StateWanted) }

func (s *Server) apiHistory(c *echo.Context) error {
	h, err := s.App.History(c.Request().Context(), queryInt(c, "entity_id", 0), int(queryInt(c, "limit", 100)), int(queryInt(c, "offset", 0)))
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(h))
	for _, e := range h {
		out = append(out, map[string]any{"id": e.ID, "entity_id": e.EntityID, "event": e.Event, "title": e.Title, "data": e.Data, "at": e.At.Unix()})
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiBlocklist(c *echo.Context) error {
	b, err := s.App.Blocklist(c.Request().Context(), 500)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(b))
	for _, e := range b {
		out = append(out, map[string]any{"id": e.ID, "title": e.Title, "reason": e.Reason, "entity_id": e.EntityID, "at": e.At.Unix()})
	}
	return c.JSON(http.StatusOK, out)
}
