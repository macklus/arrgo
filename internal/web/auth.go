package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/web/views"
)

// dummyHash is checked for unknown usernames (same cost as a real one).
var dummyHash, _ = auth.HashPassword("arrgo-dummy-password")

// MinPasswordLen is the minimum password length.
const MinPasswordLen = 10

func (s *Server) loginForm(c *echo.Context) error {
	ctx := c.Request().Context()
	if st := s.setupStep(ctx); st == stepAccess {
		return c.Redirect(http.StatusSeeOther, "/setup")
	}
	if s.authMode(ctx) == AuthOpen {
		return c.Redirect(http.StatusSeeOther, "/")
	}
	return render(c, http.StatusOK, views.Login(s.page(c, "Log in"), ""))
}

func (s *Server) loginSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	ip := c.RealIP()
	if blocked, wait := s.Limiter.Attempt(ip); blocked {
		s.Log.Warn("login blocked", "ip", ip)
		c.Response().Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		return render(c, http.StatusTooManyRequests, views.Login(s.page(c, "Log in"),
			"Too many failed attempts. Try again in "+wait.Round(time.Second).String()+"."))
	}
	user, pw := c.FormValue("username"), c.FormValue("password")
	u, err := s.App.UserByName(ctx, user)
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		return err
	}
	// Bounded password checks: each argon2id takes 64 MiB. Unknown users are checked against
	// a dummy hash, so the answer time does not tell which usernames exist.
	hash := dummyHash
	if err == nil && !u.Disabled {
		hash = u.PasswordHash()
	}
	select {
	case s.hashing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	ok, _ := auth.CheckPassword(pw, hash)
	<-s.hashing
	ok = ok && err == nil && !u.Disabled
	if !ok {
		s.Log.Info("login failed", "user", user, "ip", ip)
		time.Sleep(300 * time.Millisecond) // slows brute force down
		return render(c, http.StatusUnauthorized, views.Login(s.page(c, "Log in"), "Wrong username or password"))
	}
	s.Limiter.Reset(ip)
	_ = s.App.TouchLogin(ctx, u.ID)
	return s.startSession(c, u.ID)
}

func (s *Server) startSession(c *echo.Context, uid int64) error { return s.startSessionTo(c, uid, "/") }

func (s *Server) startSessionTo(c *echo.Context, uid int64, to string) error {
	ctx := c.Request().Context()
	if err := s.Sessions.RenewToken(ctx); err != nil { // prevents session fixation
		return err
	}
	s.Sessions.Put(ctx, sessUserID, uid)
	return c.Redirect(http.StatusSeeOther, to)
}

func (s *Server) logout(c *echo.Context) error {
	if err := s.Sessions.Destroy(c.Request().Context()); err != nil {
		return err
	}
	if s.authMode(c.Request().Context()) == AuthOpen {
		return c.Redirect(http.StatusSeeOther, "/")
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
