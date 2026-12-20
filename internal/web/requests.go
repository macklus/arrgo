package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/catalog"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

func (s *Server) requestRoutes(viewer, user, admin *echo.Group, api *echo.Group) {
	viewer.GET("/requests", s.requestsPage)
	user.GET("/requests/new", s.requestForm)
	user.POST("/requests", s.requestCreate)
	user.POST("/requests/:id/delete", s.requestDelete)
	admin.POST("/requests/:id/approve", s.requestApprove)
	admin.POST("/requests/:id/decline", s.requestDecline)

	api.GET("/requests", s.apiRequests)
	apiUser := api.Group("", apiRole(auth.RoleUser))
	apiUser.POST("/requests", s.apiRequestCreate)
	apiAdmin := api.Group("", apiRole(auth.RoleAdmin))
	apiAdmin.POST("/requests/:id/approve", s.apiRequestDecide(true))
	apiAdmin.POST("/requests/:id/decline", s.apiRequestDecide(false))
}

func (s *Server) announce(ctx context.Context, title, msg string) {
	if s.B.Announce != nil {
		s.B.Announce(ctx, core.Event{Type: core.EventRequest, Title: title, Message: msg})
	}
	s.Events.Publish(events.TopicRequests, map[string]string{"title": title})
}

// refreshAvailability marks approved requests whose item now has its files as available.
func (s *Server) refreshAvailability(ctx context.Context, rs []store.Request) {
	for i := range rs {
		r := &rs[i]
		if r.Status != store.RequestApproved || r.EntityID == 0 {
			continue
		}
		e, err := s.App.Entity(ctx, r.EntityID)
		if err != nil {
			continue
		}
		if s.entityRow(ctx, e).HasFile {
			r.Status = store.RequestAvailable
			_ = s.App.SetRequestStatus(ctx, r.ID, store.RequestAvailable)
			s.announce(ctx, "Available: "+views.EntityTitle(e), "Requested by "+r.Username)
		}
	}
}

func (s *Server) requestsPage(c *echo.Context) error {
	ctx := c.Request().Context()
	u := currentUser(c)
	var uid int64
	if u.Role != string(auth.RoleAdmin) {
		uid = u.ID
	}
	rs, err := s.App.Requests(ctx, uid, c.QueryParam("status"))
	if err != nil {
		return err
	}
	s.refreshAvailability(ctx, rs)
	rows := make([]views.RequestRow, 0, len(rs))
	for _, r := range rs {
		row := views.RequestRow{Request: r, KindPath: kindPaths[r.Kind]}
		if r.EntityID > 0 {
			if e, err := s.App.Entity(ctx, r.EntityID); err == nil {
				row.EntityURL = entityURL(e)
			}
		}
		rows = append(rows, row)
	}
	roots, _ := s.App.RootFolders(ctx, "")
	profiles, _ := s.App.Profiles(ctx)
	return render(c, http.StatusOK, views.Requests(s.settingsPage(c, "Requests"), rows, c.QueryParam("status"), roots, profiles))
}

func (s *Server) requestForm(c *echo.Context) error {
	ctx := c.Request().Context()
	k := core.MediaKind(c.QueryParamOr("kind", "movie"))
	if !k.Valid() {
		k = core.KindMovie
	}
	f := views.RequestForm{Kind: string(k), Query: strings.TrimSpace(c.QueryParam("q")), Available: s.available(k)}
	f.MetaAvailable = s.B.Meta != nil && s.B.Meta.Available(k) && (k != core.KindMovie && k != core.KindTV || s.B.TMDBConfigured == nil || s.B.TMDBConfigured())
	if f.Query != "" && f.MetaAvailable {
		res, err := s.B.Meta.Lookup(ctx, core.Query{Kind: k, Text: f.Query})
		if err != nil {
			f.Error = "Lookup failed: " + err.Error()
		}
		for _, e := range res {
			row := views.LookupRow{Entity: e, Key: lookupKey(e)}
			for prov, id := range e.IDs {
				if existing, err := s.App.EntityByProviderID(ctx, k, prov, id); err == nil {
					row.ExistingURL = entityURL(existing)
					break
				}
			}
			f.Results = append(f.Results, row)
		}
	}
	return render(c, http.StatusOK, views.RequestNew(s.settingsPage(c, "New request"), f))
}

// newRequest validates and stores a request, approving it at once for admins and users
// with auto-approve.
func (s *Server) newRequest(ctx context.Context, u store.User, r store.Request) (store.Request, error) {
	if !r.Kind.Valid() {
		return r, errors.New("unknown kind")
	}
	if r.ProviderID == "" && strings.TrimSpace(r.Title) == "" {
		return r, errors.New("pick a result or type a title")
	}
	if r.ProviderID != "" {
		prov, id, _ := strings.Cut(r.ProviderID, ":")
		if e, err := s.App.EntityByProviderID(ctx, r.Kind, prov, id); err == nil {
			return r, fmt.Errorf("%s is already in the library", views.EntityTitle(e))
		}
		if r.Title == "" && s.B.Meta != nil {
			if e, err := s.B.Meta.Get(ctx, r.Kind, catalog.GetID(r.ProviderID)); err == nil {
				r.Title, r.Year = e.Title, e.Year
			}
		}
	}
	r.UserID = u.ID
	id, err := s.App.CreateRequest(ctx, r)
	if err != nil {
		return r, err
	}
	r, _ = s.App.Request(ctx, id)
	if u.Role == string(auth.RoleAdmin) || s.App.AutoApprove(ctx, u.ID) {
		if err := s.approve(ctx, &r, u.ID, 0, 0); err != nil {
			return r, err
		}
		return r, nil
	}
	s.announce(ctx, "New request: "+r.Title, "Requested by "+u.Username+", waiting for approval.")
	return r, nil
}

// approve adds the requested item to the library (searching it) and records the decision.
func (s *Server) approve(ctx context.Context, r *store.Request, by, rootID, profileID int64) error {
	if s.B.Engine == nil {
		return errors.New("the engine is not running")
	}
	var ent core.Entity
	if r.ProviderID != "" {
		if s.B.Meta == nil {
			return errors.New("no metadata provider")
		}
		got, err := s.B.Meta.Get(ctx, r.Kind, catalog.GetID(r.ProviderID))
		if err != nil {
			return fmt.Errorf("cannot load %s: %w", r.ProviderID, err)
		}
		ent = *got
		if pl := r.Extra["platform"]; pl != "" { // games: the platform the user asked for
			if ent.Extra == nil {
				ent.Extra = map[string]string{}
			}
			ent.Extra["platform"] = pl
		}
	} else {
		ent = core.Entity{Title: r.Title, Year: r.Year, IDs: map[string]string{}, Extra: map[string]string{}}
		for k, v := range r.Extra {
			ent.Extra[k] = v
		}
	}
	if ent.Extra == nil {
		ent.Extra = map[string]string{}
	}
	ent.Kind, ent.Monitored, ent.RootID, ent.ProfileID = r.Kind, true, rootID, profileID
	ent.Extra["requested_by"] = r.Username
	if r.Kind == core.KindTV {
		applyMonitorOption(&ent, "all")
	}
	if ent.RootID == 0 {
		roots, _ := s.App.RootFolders(ctx, r.Kind)
		if len(roots) == 0 {
			return fmt.Errorf("add a root folder for %s first", r.Kind)
		}
		ent.RootID = roots[0].ID
	}
	id, err := s.B.Engine.Add(ctx, ent, true)
	if err != nil && id == 0 {
		return err
	}
	if err := s.App.DecideRequest(ctx, r.ID, store.RequestApproved, by, id, ""); err != nil {
		return err
	}
	r.Status, r.EntityID = store.RequestApproved, id
	s.announce(ctx, "Request approved: "+r.Title, "Requested by "+r.Username+"; searching now.")
	return nil
}

func (s *Server) requestCreate(c *echo.Context) error {
	ctx := c.Request().Context()
	r := store.Request{Kind: core.MediaKind(c.FormValue("kind")), ProviderID: strings.TrimSpace(c.FormValue("key")),
		Title: strings.TrimSpace(c.FormValue("title")), Year: int(formInt(c, "year")), Extra: map[string]string{}}
	for _, f := range []string{"artist", "author", "platform"} {
		if v := strings.TrimSpace(c.FormValue(f)); v != "" {
			r.Extra[f] = v
		}
	}
	r, err := s.newRequest(ctx, currentUser(c), r)
	if err != nil {
		return s.redirect(c, "/requests/new?kind="+string(r.Kind), "Cannot request: "+err.Error())
	}
	msg := "Requested " + r.Title + "; an admin will review it."
	if r.Status == store.RequestApproved {
		msg = "Requested and approved: " + r.Title + " is being searched."
	}
	return s.redirect(c, "/requests", msg)
}

func (s *Server) requestApprove(c *echo.Context) error {
	ctx := c.Request().Context()
	r, err := s.App.Request(ctx, paramInt(c, "id"))
	if err != nil {
		return err
	}
	if r.Status != store.RequestPending && r.Status != store.RequestDeclined {
		return s.redirect(c, "/requests", "This request was already approved.")
	}
	if err := s.approve(ctx, &r, currentUser(c).ID, formInt(c, "root_id"), formInt(c, "profile_id")); err != nil {
		return s.redirect(c, "/requests", "Cannot approve: "+err.Error())
	}
	return s.redirect(c, "/requests", "Approved "+r.Title+".")
}

func (s *Server) requestDecline(c *echo.Context) error {
	ctx := c.Request().Context()
	r, err := s.App.Request(ctx, paramInt(c, "id"))
	if err != nil {
		return err
	}
	if err := s.App.DecideRequest(ctx, r.ID, store.RequestDeclined, currentUser(c).ID, 0, strings.TrimSpace(c.FormValue("note"))); err != nil {
		return err
	}
	s.announce(ctx, "Request declined: "+r.Title, "Requested by "+r.Username)
	return s.redirect(c, "/requests", "Declined "+r.Title+".")
}

func (s *Server) requestDelete(c *echo.Context) error {
	ctx := c.Request().Context()
	r, err := s.App.Request(ctx, paramInt(c, "id"))
	if err != nil {
		return err
	}
	u := currentUser(c)
	if u.Role != string(auth.RoleAdmin) && (r.UserID != u.ID || r.Status != store.RequestPending) {
		return echo.ErrForbidden
	}
	if err := s.App.DeleteRequest(ctx, r.ID); err != nil {
		return err
	}
	return s.redirect(c, "/requests", "Request removed.")
}

// --- API ---

func requestJSON(r store.Request) map[string]any {
	return map[string]any{"id": r.ID, "user": r.Username, "kind": r.Kind, "key": r.ProviderID, "title": r.Title, "year": r.Year,
		"status": r.Status, "entity_id": r.EntityID, "note": r.Note, "created_at": r.CreatedAt.Unix()}
}

func (s *Server) apiRequests(c *echo.Context) error {
	ctx := c.Request().Context()
	u := currentUser(c)
	var uid int64
	if u.Role != string(auth.RoleAdmin) {
		uid = u.ID
	}
	rs, err := s.App.Requests(ctx, uid, c.QueryParam("status"))
	if err != nil {
		return err
	}
	s.refreshAvailability(ctx, rs)
	out := make([]map[string]any, 0, len(rs))
	for _, r := range rs {
		out = append(out, requestJSON(r))
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiRequestCreate(c *echo.Context) error {
	var in struct {
		Kind  string            `json:"kind"`
		Key   string            `json:"key"`
		Title string            `json:"title"`
		Year  int               `json:"year"`
		Extra map[string]string `json:"extra"`
	}
	if err := c.Bind(&in); err != nil {
		return badRequest(err)
	}
	r, err := s.newRequest(c.Request().Context(), currentUser(c), store.Request{Kind: core.MediaKind(in.Kind), ProviderID: in.Key,
		Title: in.Title, Year: in.Year, Extra: in.Extra})
	if err != nil {
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	}
	return c.JSON(http.StatusCreated, requestJSON(r))
}

func (s *Server) apiRequestDecide(approve bool) echo.HandlerFunc {
	return func(c *echo.Context) error {
		ctx := c.Request().Context()
		r, err := s.App.Request(ctx, paramInt(c, "id"))
		if err != nil {
			return err
		}
		if approve {
			var in struct {
				RootID    int64 `json:"root_id"`
				ProfileID int64 `json:"profile_id"`
			}
			_ = c.Bind(&in)
			if err := s.approve(ctx, &r, currentUser(c).ID, in.RootID, in.ProfileID); err != nil {
				return badRequest(err)
			}
		} else {
			if err := s.App.DecideRequest(ctx, r.ID, store.RequestDeclined, currentUser(c).ID, 0, c.QueryParam("note")); err != nil {
				return err
			}
			r.Status = store.RequestDeclined
		}
		r, _ = s.App.Request(ctx, r.ID)
		return c.JSON(http.StatusOK, requestJSON(r))
	}
}
