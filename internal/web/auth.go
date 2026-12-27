package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/store"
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
	userKey := "user:" + strings.ToLower(strings.TrimSpace(user))
	if blocked, wait := s.UserLimiter.Attempt(userKey); blocked {
		s.Log.Warn("login blocked for the user", "user", user, "ip", ip)
		c.Response().Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		return render(c, http.StatusTooManyRequests, views.Login(s.page(c, "Log in"),
			"Too many failed attempts. Try again in "+wait.Round(time.Second).String()+"."))
	}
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
	ok, cerr := s.checkPassword(ctx, pw, hash)
	if cerr != nil {
		return cerr
	}
	ok = ok && err == nil && !u.Disabled
	if !ok {
		s.Log.Info("login failed", "user", user, "ip", ip)
		time.Sleep(300 * time.Millisecond) // slows brute force down
		return render(c, http.StatusUnauthorized, views.Login(s.page(c, "Log in"), "Wrong username or password"))
	}
	s.Limiter.Reset(ip)
	s.UserLimiter.Reset(userKey)
	_ = s.App.TouchLogin(ctx, u.ID)
	return s.startSession(c, u.ID)
}

func (s *Server) startSession(c *echo.Context, uid int64) error { return s.startSessionTo(c, uid, "/") }

func (s *Server) startSessionTo(c *echo.Context, uid int64, to string) error {
	ctx := c.Request().Context()
	u, err := s.App.UserByID(ctx, uid)
	if err != nil {
		return err
	}
	if err := s.Sessions.RenewToken(ctx); err != nil { // prevents session fixation
		return err
	}
	s.Sessions.Put(ctx, sessUserID, uid)
	s.Sessions.Put(ctx, sessPwTag, pwTag(u.PasswordHash()))
	return c.Redirect(http.StatusSeeOther, to)
}

// pwTag identifies a password hash without revealing it. A session holds the tag of its
// user's password: a password change ends the other sessions, and a session never passes to
// a later user that reuses the id of a deleted one.
func pwTag(hash string) string {
	h := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(h[:8])
}

// sessionUser loads the user of the session. The user is reloaded on every request: role
// changes and disabling apply at once.
func (s *Server) sessionUser(ctx context.Context) (store.User, bool) {
	uid := s.Sessions.GetInt64(ctx, sessUserID)
	if uid == 0 {
		return store.User{}, false
	}
	u, err := s.App.UserByID(ctx, uid)
	if err != nil || u.Disabled || s.Sessions.GetString(ctx, sessPwTag) != pwTag(u.PasswordHash()) {
		_ = s.Sessions.Destroy(ctx)
		return store.User{}, false
	}
	return u, true
}

// checkPassword runs argon2id with bounded concurrency: each check takes 64 MiB.
func (s *Server) checkPassword(ctx context.Context, pw, hash string) (bool, error) {
	select {
	case s.hashing <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-s.hashing }()
	ok, _ := auth.CheckPassword(pw, hash)
	return ok, nil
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
