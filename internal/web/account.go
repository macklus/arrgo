package web

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/web/views"
)

// needAccount sends the open-access visitor (no login, no account) to the access settings.
func (s *Server) needAccount(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if currentUser(c).ID == 0 {
			return s.redirect(c, "/settings/users", "Login is off, so there are no accounts: turn login on first.")
		}
		return next(c)
	}
}

func (s *Server) account(c *echo.Context) error {
	return s.renderAccount(c, "")
}

func (s *Server) renderAccount(c *echo.Context, newToken string) error {
	ctx := c.Request().Context()
	u := currentUser(c)
	toks, err := s.App.Tokens(ctx, u.ID)
	if err != nil {
		return err
	}
	p := s.page(c, "Account")
	p.Flash = s.Sessions.PopString(ctx, sessFlash)
	return render(c, http.StatusOK, views.Account(p, toks, newToken))
}

func (s *Server) accountPassword(c *echo.Context) error {
	ctx := c.Request().Context()
	u := currentUser(c)
	if ok, _ := auth.CheckPassword(c.FormValue("current"), u.PasswordHash()); !ok {
		return s.redirect(c, "/account", "The current password is wrong.")
	}
	pw := c.FormValue("password")
	if len(pw) < MinPasswordLen {
		return s.redirect(c, "/account", "The new password needs at least 10 characters.")
	}
	h, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := s.App.SetPassword(ctx, u.ID, h); err != nil {
		return err
	}
	if err := s.Sessions.RenewToken(ctx); err != nil {
		return err
	}
	return s.redirect(c, "/account", "Password changed.")
}

func (s *Server) tokenCreate(c *echo.Context) error {
	ctx := c.Request().Context()
	// Any user may hold tokens: a token has the role of its user.
	name := strings.TrimSpace(c.FormValue("name"))
	if name == "" {
		name = "token"
	}
	tok, hash, err := auth.NewAPIToken()
	if err != nil {
		return err
	}
	if _, err := s.App.CreateToken(ctx, currentUser(c).ID, name, hash); err != nil {
		return err
	}
	return s.renderAccount(c, tok)
}

func (s *Server) tokenDelete(c *echo.Context) error {
	if err := s.App.DeleteToken(c.Request().Context(), currentUser(c).ID, paramInt(c, "id")); err != nil {
		return err
	}
	return s.redirect(c, "/account", "Token deleted.")
}
