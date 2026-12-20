package web

import (
	"net/http"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
)

// apiRoutes registers the authenticated REST endpoints.
func (s *Server) apiRoutes(g *echo.Group) {
	g.GET("/profiles", s.apiProfiles)
	g.GET("/rootfolders", s.apiRoots)
	admin := g.Group("", apiRole(auth.RoleAdmin))
	admin.POST("/profiles", s.apiProfileSave)
	admin.PUT("/profiles/:id", s.apiProfileSave)
	admin.DELETE("/profiles/:id", s.apiProfileDelete)
	admin.POST("/rootfolders", s.apiRootSave)
	admin.DELETE("/rootfolders/:id", s.apiRootDelete)
	admin.GET("/users", s.apiUsers)
	s.apiLibraryRoutes(g)
}

func badRequest(err error) error { return echo.NewHTTPError(http.StatusBadRequest, err.Error()) }

type apiProfile struct {
	ID int64 `json:"id"`
	store.Profile
}

func (s *Server) apiProfiles(c *echo.Context) error {
	ps, err := s.App.Profiles(c.Request().Context())
	if err != nil {
		return err
	}
	out := make([]apiProfile, 0, len(ps))
	for _, p := range ps {
		out = append(out, apiProfile{ID: p.ID, Profile: p})
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiProfileSave(c *echo.Context) error {
	var p store.Profile
	if err := c.Bind(&p.Profile); err != nil {
		return badRequest(err)
	}
	p.ID = paramInt(c, "id")
	id, err := s.App.SaveProfile(c.Request().Context(), p)
	if err != nil {
		return badRequest(err)
	}
	p.ID = id
	return c.JSON(http.StatusOK, apiProfile{ID: id, Profile: p})
}

func (s *Server) apiProfileDelete(c *echo.Context) error {
	if err := s.App.DeleteProfile(c.Request().Context(), paramInt(c, "id")); err != nil {
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	}
	return c.NoContent(http.StatusNoContent)
}

type apiRoot struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	ProfileID int64  `json:"profile_id"`
	FreeBytes int64  `json:"free_bytes"`
}

func (s *Server) apiRoots(c *echo.Context) error {
	rs, err := s.App.RootFolders(c.Request().Context(), core.MediaKind(c.QueryParam("kind")))
	if err != nil {
		return err
	}
	out := make([]apiRoot, 0, len(rs))
	for _, r := range rs {
		out = append(out, apiRoot{ID: r.ID, Kind: string(r.Kind), Path: r.Path, ProfileID: r.ProfileID, FreeBytes: r.FreeBytes()})
	}
	return c.JSON(http.StatusOK, out)
}

func (s *Server) apiRootSave(c *echo.Context) error {
	var in apiRoot
	if err := c.Bind(&in); err != nil {
		return badRequest(err)
	}
	r := store.RootFolder{Kind: core.MediaKind(in.Kind), Path: in.Path, ProfileID: in.ProfileID}
	if err := r.Writable(); err != nil {
		return badRequest(err)
	}
	id, err := s.App.SaveRootFolder(c.Request().Context(), r)
	if err != nil {
		return badRequest(err)
	}
	in.ID = id
	return c.JSON(http.StatusOK, in)
}

func (s *Server) apiRootDelete(c *echo.Context) error {
	if err := s.App.DeleteRootFolder(c.Request().Context(), paramInt(c, "id")); err != nil {
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	}
	return c.NoContent(http.StatusNoContent)
}

func (s *Server) apiUsers(c *echo.Context) error {
	us, err := s.App.Users(c.Request().Context())
	if err != nil {
		return err
	}
	type out struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Role     string `json:"role"`
		Disabled bool   `json:"disabled"`
	}
	res := make([]out, 0, len(us))
	for _, u := range us {
		res = append(res, out{u.ID, u.Username, u.Role, u.Disabled})
	}
	return c.JSON(http.StatusOK, res)
}
