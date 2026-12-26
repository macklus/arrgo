package web

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/search/quality"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

func (s *Server) settingsRoutes(g *echo.Group) {
	g.GET("", s.settingsIndex)
	g.GET("/profiles", s.profilesPage)
	g.GET("/profiles/new", s.profileForm)
	g.GET("/profiles/:id", s.profileForm)
	g.POST("/profiles", s.profileSave)
	g.POST("/profiles/:id/delete", s.profileDelete)
	g.GET("/roots", s.rootsPage)
	g.POST("/roots", s.rootSave)
	g.POST("/naming", s.namingSave)
	g.GET("/naming/preview", s.namingPreview)
	g.POST("/roots/:id/delete", s.rootDelete)
	g.GET("/users", s.usersPage)
	g.POST("/users", s.userCreate)
	g.POST("/users/:id", s.userUpdate)
	g.POST("/users/:id/password", s.userPassword)
	g.POST("/users/:id/delete", s.userDelete)
	g.POST("/access/open", s.accessOpen)
	g.POST("/access/login", s.accessLogin)
}

// settingsPage builds a page with the pending flash message.
func (s *Server) settingsPage(c *echo.Context, title string) views.Page {
	p := s.page(c, title)
	p.Flash = s.Sessions.PopString(c.Request().Context(), sessFlash)
	return p
}

func (s *Server) settingsIndex(c *echo.Context) error {
	return render(c, http.StatusOK, views.SettingsIndex(s.settingsPage(c, "Settings"), s.settingsSections))
}

// --- profiles ---

func (s *Server) profilesPage(c *echo.Context) error {
	ps, err := s.App.Profiles(c.Request().Context())
	if err != nil {
		return err
	}
	return render(c, http.StatusOK, views.Profiles(s.settingsPage(c, "Quality profiles"), ps))
}

func (s *Server) profileForm(c *echo.Context) error {
	p := store.Profile{Profile: quality.Profile{Kind: c.QueryParamOr("kind", "movie"), Upgrades: true}}
	if id := paramInt(c, "id"); id > 0 {
		var err error
		if p, err = s.App.Profile(c.Request().Context(), id); err != nil {
			return err
		}
	}
	return render(c, http.StatusOK, views.ProfileForm(s.settingsPage(c, "Quality profile"), p, quality.ScaleFor(p.Kind), ""))
}

// profileFromForm reads a profile from the form. Qualities come as checkboxes in scale order.
func profileFromForm(c *echo.Context) store.Profile {
	p := store.Profile{ID: formInt(c, "id")}
	p.Name = strings.TrimSpace(c.FormValue("name"))
	p.Kind = c.FormValue("kind")
	vals, _ := c.FormValues()
	chosen := map[string]bool{}
	for _, q := range vals["qualities"] {
		chosen[q] = true
	}
	for _, q := range quality.ScaleFor(p.Kind) {
		if chosen[q] {
			p.Qualities = append(p.Qualities, q)
		}
	}
	p.Min, p.Max, p.Cutoff = c.FormValue("min"), c.FormValue("max"), c.FormValue("cutoff")
	p.Upgrades = formBool(c, "upgrades")
	p.DelayMin = int(formInt(c, "delay_minutes"))
	p.Prefer.Languages = splitList(c.FormValue("languages"))
	p.Prefer.Codecs = splitList(c.FormValue("codecs"))
	p.Prefer.Groups = splitList(c.FormValue("groups"))
	p.Prefer.Blocked = splitList(c.FormValue("blocked"))
	for _, q := range p.Qualities {
		lo, hi := parseFloat(c.FormValue("size_min_"+q)), parseFloat(c.FormValue("size_max_"+q))
		if lo > 0 || hi > 0 {
			p.Sizes = append(p.Sizes, quality.SizeLimit{Quality: q, MinMB: lo, MaxMB: hi})
		}
	}
	return p
}

func (s *Server) profileSave(c *echo.Context) error {
	p := profileFromForm(c)
	if p.Name == "" {
		return render(c, http.StatusUnprocessableEntity, views.ProfileForm(s.page(c, "Quality profile"), p, quality.ScaleFor(p.Kind), "The name is required."))
	}
	if !core.MediaKind(p.Kind).Valid() {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown kind")
	}
	if _, err := s.App.SaveProfile(c.Request().Context(), p); err != nil {
		return render(c, http.StatusUnprocessableEntity, views.ProfileForm(s.page(c, "Quality profile"), p, quality.ScaleFor(p.Kind), err.Error()))
	}
	return s.redirect(c, "/settings/profiles", "Profile "+p.Name+" saved.")
}

func (s *Server) profileDelete(c *echo.Context) error {
	if err := s.App.DeleteProfile(c.Request().Context(), paramInt(c, "id")); err != nil {
		return s.redirect(c, "/settings/profiles", "Cannot delete: "+err.Error())
	}
	return s.redirect(c, "/settings/profiles", "Profile deleted.")
}

// --- root folders ---

func (s *Server) rootsPage(c *echo.Context) error {
	return s.renderRoots(c, http.StatusOK, s.namingRows(c.Request().Context(), s.rootPaths(c.Request().Context())), "")
}

// renderRoots shows the root folders and the folder and file name patterns (rows, with
// errMsg when they did not save).
func (s *Server) renderRoots(c *echo.Context, status int, rows []views.NamingRow, errMsg string) error {
	ctx := c.Request().Context()
	roots, err := s.App.RootFolders(ctx, "")
	if err != nil {
		return err
	}
	ps, err := s.App.Profiles(ctx)
	if err != nil {
		return err
	}
	return render(c, status, views.Roots(s.settingsPage(c, "Root folders"), roots, ps, views.NamingForm{Rows: rows, Error: errMsg}))
}

func (s *Server) rootSave(c *echo.Context) error {
	r := store.RootFolder{ID: formInt(c, "id"), Kind: core.MediaKind(c.FormValue("kind")),
		Path: strings.TrimRight(strings.TrimSpace(c.FormValue("path")), "/"), ProfileID: formInt(c, "profile_id")}
	if err := r.Writable(); err != nil {
		return s.redirect(c, "/settings/roots", "The folder is not usable: "+err.Error())
	}
	if _, err := s.App.SaveRootFolder(c.Request().Context(), r); err != nil {
		return s.redirect(c, "/settings/roots", "Cannot save: "+err.Error())
	}
	return s.redirect(c, "/settings/roots", "Root folder "+r.Path+" saved.")
}

func (s *Server) rootDelete(c *echo.Context) error {
	if err := s.App.DeleteRootFolder(c.Request().Context(), paramInt(c, "id")); err != nil {
		return s.redirect(c, "/settings/roots", "Cannot delete: "+err.Error())
	}
	return s.redirect(c, "/settings/roots", "Root folder deleted.")
}

// --- users ---

func (s *Server) usersPage(c *echo.Context) error {
	us, err := s.App.Users(c.Request().Context())
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	acc := views.Access{Open: s.authMode(ctx) == AuthOpen}
	if a, err := s.App.AdminUser(ctx); err == nil {
		acc.Admin = a.Username
	}
	return render(c, http.StatusOK, views.Users(s.settingsPage(c, "Users"), us, currentUser(c).ID, acc))
}

// accessOpen turns the login off: whoever reaches arrgo is the administrator.
func (s *Server) accessOpen(c *echo.Context) error {
	ctx := c.Request().Context()
	if err := s.App.SetSetting(ctx, SettingAuthMode, AuthOpen); err != nil {
		return err
	}
	s.Log.Warn("login turned off", "by", currentUser(c).Username)
	_ = s.Sessions.Destroy(ctx)
	s.flash(c, "Login is off: anyone who reaches arrgo has full access.")
	return c.Redirect(http.StatusSeeOther, "/settings/users")
}

// accessLogin turns the login on. Without an administrator one is created here.
func (s *Server) accessLogin(c *echo.Context) error {
	ctx := c.Request().Context()
	admin, err := s.App.AdminUser(ctx)
	if err != nil {
		name, pw := strings.TrimSpace(c.FormValue("username")), c.FormValue("password")
		switch {
		case name == "" || len(pw) < MinPasswordLen:
			return s.redirect(c, "/settings/users", "The administrator needs a username and a password of at least 10 characters.")
		case pw != c.FormValue("confirm"):
			return s.redirect(c, "/settings/users", "The passwords do not match.")
		}
		h, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		id, err := s.App.CreateAdmin(ctx, name, h)
		if err != nil {
			return s.redirect(c, "/settings/users", "Cannot create the administrator: "+err.Error())
		}
		if err := s.App.SetSetting(ctx, SettingAuthMode, AuthUsers); err != nil {
			return err
		}
		s.Log.Info("login turned on", "admin", name)
		return s.startSessionTo(c, id, "/settings/users")
	}
	if err := s.App.SetSetting(ctx, SettingAuthMode, AuthUsers); err != nil {
		return err
	}
	s.Log.Info("login turned on", "admin", admin.Username)
	s.flash(c, "Login is on: log in as "+admin.Username+".")
	return c.Redirect(http.StatusSeeOther, "/login")
}

func (s *Server) userCreate(c *echo.Context) error {
	name, pw, role := strings.TrimSpace(c.FormValue("username")), c.FormValue("password"), auth.Role(c.FormValue("role"))
	if name == "" || len(pw) < MinPasswordLen || !role.Valid() {
		return s.redirect(c, "/settings/users", "A username, a valid role and a password of at least 10 characters are required.")
	}
	if role == auth.RoleAdmin {
		return s.redirect(c, "/settings/users", "arrgo has a single administrator: new users are users or viewers.")
	}
	h, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if _, err := s.App.CreateUser(c.Request().Context(), name, h, string(role)); err != nil {
		return s.redirect(c, "/settings/users", "Cannot create the user: it probably exists already.")
	}
	s.Log.Info("user created", "user", name, "role", role, "by", currentUser(c).Username)
	return s.redirect(c, "/settings/users", "User "+name+" created.")
}

// keepsAnAdmin reports whether changing user id to (role, disabled) leaves at least one enabled admin.
func (s *Server) keepsAnAdmin(c *echo.Context, id int64, role auth.Role, disabled bool) bool {
	ctx := c.Request().Context()
	u, err := s.App.UserByID(ctx, id)
	if err != nil || u.Role != string(auth.RoleAdmin) || u.Disabled {
		return true
	}
	if role == auth.RoleAdmin && !disabled {
		return true
	}
	n, _ := s.App.CountAdmins(ctx)
	return n > 1
}

func (s *Server) userUpdate(c *echo.Context) error {
	id, role, disabled := paramInt(c, "id"), auth.Role(c.FormValue("role")), formBool(c, "disabled")
	if !role.Valid() {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown role")
	}
	if role == auth.RoleAdmin {
		if u, err := s.App.UserByID(c.Request().Context(), id); err != nil || u.Role != string(auth.RoleAdmin) {
			return s.redirect(c, "/settings/users", "arrgo has a single administrator: other users are users or viewers.")
		}
	}
	if !s.keepsAnAdmin(c, id, role, disabled) {
		return s.redirect(c, "/settings/users", "At least one enabled admin must remain.")
	}
	if err := s.App.UpdateUser(c.Request().Context(), id, string(role), disabled); err != nil {
		return err
	}
	if err := s.App.SetAutoApprove(c.Request().Context(), id, formBool(c, "auto_approve")); err != nil {
		return err
	}
	return s.redirect(c, "/settings/users", "User updated.")
}

func (s *Server) userPassword(c *echo.Context) error {
	pw := c.FormValue("password")
	if len(pw) < MinPasswordLen {
		return s.redirect(c, "/settings/users", "The password needs at least 10 characters.")
	}
	h, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := s.App.SetPassword(c.Request().Context(), paramInt(c, "id"), h); err != nil {
		return err
	}
	return s.redirect(c, "/settings/users", "Password reset.")
}

func (s *Server) userDelete(c *echo.Context) error {
	id := paramInt(c, "id")
	if id == currentUser(c).ID {
		return s.redirect(c, "/settings/users", "You cannot delete yourself.")
	}
	if !s.keepsAnAdmin(c, id, auth.RoleViewer, true) {
		return s.redirect(c, "/settings/users", "At least one enabled admin must remain.")
	}
	if err := s.App.DeleteUser(c.Request().Context(), id); err != nil {
		return err
	}
	return s.redirect(c, "/settings/users", "User deleted.")
}
