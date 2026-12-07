package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/telegram"
	"github.com/macklus/arrgo/internal/web/views"
)

// Settings keys of the Telegram application credentials edited from the web.
const (
	settingTGAPIID   = "telegram_api_id"
	settingTGAPIHash = "telegram_api_hash"
	sessTGPhone      = "tg_phone"
	sessTGHash       = "tg_code_hash"
	sessTGStep       = "tg_step"
)

func (s *Server) telegramRoutes(admin *echo.Group) {
	admin.GET("/telegram", s.telegramPage)
	admin.POST("/telegram/app", s.telegramApp)
	admin.POST("/telegram/app/reset", s.telegramAppReset)
	admin.POST("/telegram/code", s.telegramCode)
	admin.POST("/telegram/signin", s.telegramSignIn)
	admin.POST("/telegram/password", s.telegramPassword)
	admin.POST("/telegram/logout", s.telegramLogout)
}

func (s *Server) tg() telegram.API {
	if s.B.Telegram == nil {
		return nil
	}
	return s.B.Telegram()
}

// The page is a wizard: application credentials (api_id, api_hash), then the account login
// (phone, code, two-step password), then the logged-in account. Each step hides the others.
func (s *Server) telegramPage(c *echo.Context) error {
	ctx := c.Request().Context()
	st := views.TelegramState{Step: s.Sessions.GetString(ctx, sessTGStep), Phone: s.Sessions.GetString(ctx, sessTGPhone),
		APIID: s.App.Setting(ctx, settingTGAPIID, "")}
	api := s.tg()
	if api != nil {
		st.Configured = api.Configured()
		// Credentials that work without the stored hash come from config.yaml: the web cannot change them.
		st.FromConfig = st.Configured && s.App.Setting(ctx, settingTGAPIHash, "") == ""
		if st.Configured && st.Step == "" {
			sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			name, err := api.Self(sctx)
			cancel()
			switch {
			case err == nil:
				st.Account = name
			case !errors.Is(err, telegram.ErrNotAuthorized):
				st.Error = err.Error()
			}
		}
	}
	return render(c, http.StatusOK, views.TelegramPage(s.settingsPage(c, "Telegram"), st))
}

func (s *Server) telegramApp(c *echo.Context) error {
	ctx := c.Request().Context()
	id := strings.TrimSpace(c.FormValue("api_id"))
	hash := strings.TrimSpace(c.FormValue("api_hash"))
	if n, err := strconv.Atoi(id); err != nil || n <= 0 {
		return s.redirect(c, "/settings/telegram", "The api_id is a number.")
	}
	if hash == "" {
		return s.redirect(c, "/settings/telegram", "Enter the api_hash too.")
	}
	if err := s.App.SetSetting(ctx, settingTGAPIID, id); err != nil {
		return err
	}
	if err := s.App.SetSetting(ctx, settingTGAPIHash, hash); err != nil {
		return err
	}
	s.restartTG()
	return s.redirect(c, "/settings/telegram", "Application credentials saved: now log in with your account.")
}

// telegramAppReset forgets the stored api_hash (the api_id stays as a suggestion) so other
// credentials can be entered. Not while an account is logged in: log out first.
func (s *Server) telegramAppReset(c *echo.Context) error {
	ctx := c.Request().Context()
	if api := s.tg(); api != nil && api.Configured() {
		sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, err := api.Self(sctx)
		cancel()
		if err == nil {
			return s.redirect(c, "/settings/telegram", "Log out of the Telegram account first.")
		}
	}
	s.clearTGLogin(c)
	if err := s.App.SetSetting(ctx, settingTGAPIHash, ""); err != nil {
		return err
	}
	s.restartTG()
	return s.redirect(c, "/settings/telegram", "Enter the application credentials.")
}

// restartTG drops the running Telegram client so the next use connects with the current
// credentials.
func (s *Server) restartTG() {
	if c, ok := s.tg().(interface{ Close() }); ok {
		c.Close()
	}
}

func (s *Server) telegramCode(c *echo.Context) error {
	ctx := c.Request().Context()
	phone := strings.ReplaceAll(strings.TrimSpace(c.FormValue("phone")), " ", "")
	if phone == "" || s.tg() == nil {
		return s.redirect(c, "/settings/telegram", "Enter the phone number of the account, with the country code.")
	}
	hash, err := s.tg().SendCode(ctx, phone)
	if err != nil {
		return s.redirect(c, "/settings/telegram", "Telegram refused to send the code: "+err.Error())
	}
	s.Sessions.Put(ctx, sessTGPhone, phone)
	s.Sessions.Put(ctx, sessTGHash, hash)
	s.Sessions.Put(ctx, sessTGStep, "code")
	return s.redirect(c, "/settings/telegram", "Telegram sent a login code to your Telegram apps.")
}

func (s *Server) telegramSignIn(c *echo.Context) error {
	ctx := c.Request().Context()
	phone, hash := s.Sessions.GetString(ctx, sessTGPhone), s.Sessions.GetString(ctx, sessTGHash)
	err := s.tg().SignIn(ctx, phone, strings.TrimSpace(c.FormValue("code")), hash)
	switch {
	case errors.Is(err, telegram.ErrPasswordNeeded):
		s.Sessions.Put(ctx, sessTGStep, "password")
		return s.redirect(c, "/settings/telegram", "This account has two-step verification: enter its password.")
	case err != nil:
		return s.redirect(c, "/settings/telegram", "Login failed: "+err.Error())
	}
	s.clearTGLogin(c)
	s.Log.Info("telegram account logged in", "by", currentUser(c).Username)
	return s.redirect(c, "/settings/telegram", "Logged in.")
}

func (s *Server) telegramPassword(c *echo.Context) error {
	if err := s.tg().Password(c.Request().Context(), c.FormValue("password")); err != nil {
		return s.redirect(c, "/settings/telegram", "Wrong password: "+err.Error())
	}
	s.clearTGLogin(c)
	return s.redirect(c, "/settings/telegram", "Logged in.")
}

func (s *Server) clearTGLogin(c *echo.Context) {
	ctx := c.Request().Context()
	for _, k := range []string{sessTGPhone, sessTGHash, sessTGStep} {
		s.Sessions.Remove(ctx, k)
	}
}

func (s *Server) telegramLogout(c *echo.Context) error {
	s.clearTGLogin(c)
	if api := s.tg(); api != nil {
		if err := api.LogOut(c.Request().Context()); err != nil && !errors.Is(err, telegram.ErrNotAuthorized) {
			return s.redirect(c, "/settings/telegram", "Logout: "+err.Error())
		}
	}
	// Back to the first step: the application credentials are asked for again.
	if err := s.App.SetSetting(c.Request().Context(), settingTGAPIHash, ""); err != nil {
		return err
	}
	s.restartTG()
	return s.redirect(c, "/settings/telegram", "Logged out; the session file was deleted.")
}
