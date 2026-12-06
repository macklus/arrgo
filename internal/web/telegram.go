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

func (s *Server) telegramPage(c *echo.Context) error {
	ctx := c.Request().Context()
	st := views.TelegramState{Step: s.Sessions.GetString(ctx, sessTGStep), Phone: s.Sessions.GetString(ctx, sessTGPhone),
		APIIDSet: s.App.Setting(ctx, settingTGAPIID, "") != ""}
	api := s.tg()
	if api != nil {
		st.Configured = api.Configured()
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
	if _, err := strconv.Atoi(id); err != nil && id != "" {
		return s.redirect(c, "/settings/telegram", "The api_id is a number.")
	}
	if err := s.App.SetSetting(ctx, settingTGAPIID, id); err != nil {
		return err
	}
	if h := strings.TrimSpace(c.FormValue("api_hash")); h != "" || id == "" {
		if err := s.App.SetSetting(ctx, settingTGAPIHash, h); err != nil {
			return err
		}
	}
	return s.redirect(c, "/settings/telegram", "Application credentials saved.")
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
	return s.redirect(c, "/settings/telegram", "Logged out; the session file was deleted.")
}
