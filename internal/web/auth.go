package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/auth"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/web/views"
)

// MinPasswordLen is the minimum password length.
const MinPasswordLen = 10

func (s *Server) setupForm(c *echo.Context) error {
	if !s.noUsers(c.Request().Context()) {
		return c.Redirect(http.StatusSeeOther, "/login")
	}
	return render(c, http.StatusOK, views.Setup(s.page(c, "Create administrator"), ""))
}

func (s *Server) setupSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if !s.noUsers(ctx) {
		return echo.ErrForbidden
	}
	user, pw := strings.TrimSpace(c.FormValue("username")), c.FormValue("password")
	if user == "" || len(pw) < MinPasswordLen {
		return render(c, http.StatusUnprocessableEntity, views.Setup(s.page(c, "Create administrator"),
			"A username and a password of at least 10 characters are required"))
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	id, err := s.App.CreateFirstAdmin(ctx, user, hash)
	if err != nil {
		return echo.ErrForbidden
	}
	s.Log.Info("admin created", "user", user)
	return s.startSession(c, id)
}

func (s *Server) loginForm(c *echo.Context) error {
	if s.noUsers(c.Request().Context()) {
		return c.Redirect(http.StatusSeeOther, "/setup")
	}
	return render(c, http.StatusOK, views.Login(s.page(c, "Log in"), ""))
}

func (s *Server) loginSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	ip := c.RealIP()
	if blocked, wait := s.Limiter.Blocked(ip); blocked {
		s.Log.Warn("login blocked", "ip", ip)
		c.Response().Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		return render(c, http.StatusTooManyRequests, views.Login(s.page(c, "Log in"),
			"Too many failed attempts. Try again in "+wait.Round(time.Second).String()+"."))
	}
	user, pw := c.FormValue("username"), c.FormValue("password")
	u, err := s.App.UserByName(ctx, user)
	ok := false
	switch {
	case err == nil && !u.Disabled:
		ok, _ = auth.CheckPassword(pw, u.PasswordHash())
	case err != nil && !errors.Is(err, core.ErrNotFound):
		return err
	}
	if !ok {
		s.Limiter.Fail(ip)
		s.Log.Info("login failed", "user", user, "ip", ip)
		time.Sleep(300 * time.Millisecond) // slows brute force down
		return render(c, http.StatusUnauthorized, views.Login(s.page(c, "Log in"), "Wrong username or password"))
	}
	s.Limiter.Reset(ip)
	_ = s.App.TouchLogin(ctx, u.ID)
	return s.startSession(c, u.ID)
}

func (s *Server) startSession(c *echo.Context, uid int64) error {
	ctx := c.Request().Context()
	if err := s.Sessions.RenewToken(ctx); err != nil { // prevents session fixation
		return err
	}
	s.Sessions.Put(ctx, sessUserID, uid)
	return c.Redirect(http.StatusSeeOther, "/")
}

func (s *Server) logout(c *echo.Context) error {
	if err := s.Sessions.Destroy(c.Request().Context()); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/login")
}

func (s *Server) home(c *echo.Context) error {
	return render(c, http.StatusOK, views.Home(s.page(c, "Home")))
}

func (s *Server) apiMe(c *echo.Context) error {
	u := currentUser(c)
	return c.JSON(http.StatusOK, map[string]any{"id": u.ID, "username": u.Username, "role": u.Role})
}
