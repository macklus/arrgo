package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/telegram"
	"github.com/macklus/arrgo/internal/web/views"
)

// Session keys of a login in progress, one set per account.
const (
	sessTGPhone = "tg_phone:"
	sessTGHash  = "tg_code_hash:"
	sessTGStep  = "tg_step:"
)

func (s *Server) telegramRoutes(admin *echo.Group) {
	// The Telegram settings page of earlier versions.
	admin.GET("/telegram", func(c *echo.Context) error {
		return c.Redirect(http.StatusMovedPermanently, "/settings/sources/telegram")
	})
	admin.GET("/sources/telegram", s.telegramPage)
	admin.GET("/sources/telegram/accounts/new", s.tgAccountNew)
	admin.POST("/sources/telegram/accounts", s.tgAccountCreate)
	admin.GET("/sources/telegram/accounts/:aid", s.tgAccountPage)
	admin.POST("/sources/telegram/accounts/:aid", s.tgAccountUpdate)
	admin.POST("/sources/telegram/accounts/:aid/code", s.tgCode)
	admin.POST("/sources/telegram/accounts/:aid/signin", s.tgSignIn)
	admin.POST("/sources/telegram/accounts/:aid/password", s.tgPassword)
	admin.POST("/sources/telegram/accounts/:aid/logout", s.tgLogout)
	admin.POST("/sources/telegram/accounts/:aid/delete", s.tgDelete)
}

// tgAPI is the client of an account (nil when Telegram is not available).
func (s *Server) tgAPI(id int64) telegram.API {
	if s.B == nil || s.B.Telegram == nil {
		return nil
	}
	return s.B.Telegram.ForAccount(id).API
}

func tgAccountURL(id int64) string { return fmt.Sprintf("/settings/sources/telegram/accounts/%d", id) }

// configApp reports whether config.yaml has application credentials.
func (s *Server) configApp() bool {
	if s.B == nil || s.B.Telegram == nil || s.B.Telegram.Creds == nil {
		return false
	}
	id, hash := s.B.Telegram.Creds()
	return id != 0 && hash != ""
}

// tgSelf is the state of an account: its name when logged in.
func (s *Server) tgSelf(ctx context.Context, id int64) (string, string, error) {
	api := s.tgAPI(id)
	if api == nil {
		return "", "error", errors.New("telegram is not available")
	}
	if !api.Configured() {
		return "", "creds", nil
	}
	sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	name, err := api.Self(sctx)
	switch {
	case err == nil:
		return name, "ok", nil
	case errors.Is(err, telegram.ErrNotAuthorized):
		return "", "login", nil
	}
	return "", "error", err
}

// telegramChannels are the Telegram sources, by account id.
func (s *Server) telegramChannels(ctx context.Context) (all []store.Component, byAccount map[int64][]store.Component, err error) {
	comps, err := s.App.Components(ctx, store.TableSources)
	byAccount = map[int64][]store.Component{}
	for _, c := range comps {
		if c.Type == "telegram" {
			all = append(all, c)
			id, _ := strconv.ParseInt(c.Get("account"), 10, 64)
			byAccount[id] = append(byAccount[id], c)
		}
	}
	return all, byAccount, err
}

func (s *Server) telegramPage(c *echo.Context) error {
	ctx := c.Request().Context()
	k, _ := views.SourceKindOf("telegram")
	d, err := s.sourcesData(ctx, "telegram")
	if err != nil {
		return err
	}
	_, byAccount, _ := s.telegramChannels(ctx)
	// Each account is asked who it is, at the same time: a slow one does not hold the others.
	var wg sync.WaitGroup
	for i := range d.Accounts {
		a := &d.Accounts[i]
		a.Channels = len(byAccount[a.ID])
		wg.Add(1)
		go func() {
			defer wg.Done()
			name, state, err := s.tgSelf(ctx, a.ID)
			a.Self, a.State = name, state
			if err != nil {
				a.Error = err.Error()
			}
		}()
	}
	wg.Wait()
	return render(c, http.StatusOK, views.TelegramSourcesPage(s.settingsPage(c, "Download sources"), k, d))
}

// suggestedAPIID is the api_id of an existing account, offered for a new one.
func (s *Server) suggestedAPIID(ctx context.Context) string {
	accs, _ := s.App.TelegramAccounts(ctx)
	for _, a := range accs {
		if a.APIID != 0 {
			return strconv.Itoa(a.APIID)
		}
	}
	return ""
}

func (s *Server) tgAccountNew(c *echo.Context) error {
	ctx := c.Request().Context()
	a := views.TGAccountPage{New: true, ConfigApp: s.configApp(), SuggestID: s.suggestedAPIID(ctx)}
	if accs, _ := s.App.TelegramAccounts(ctx); len(accs) == 0 {
		a.Account.Name = "Telegram"
	}
	return render(c, http.StatusOK, views.TelegramAccount(s.settingsPage(c, "Download sources"), a))
}

// tgAccountForm reads the name and the application of an account into acc. An empty
// api_hash keeps the stored one.
func (s *Server) tgAccountForm(c *echo.Context, acc *store.TelegramAccount) error {
	acc.Name = strings.TrimSpace(c.FormValue("name"))
	if acc.Name == "" {
		return errors.New("enter a name for the account")
	}
	id, hash := strings.TrimSpace(c.FormValue("api_id")), strings.TrimSpace(c.FormValue("api_hash"))
	switch {
	case id == "" && hash == "" && s.configApp():
		acc.APIID, acc.APIHash = 0, ""
	case id == "":
		return errors.New("enter the api_id of the application (a number, from my.telegram.org)")
	default:
		n, err := strconv.Atoi(id)
		if err != nil || n <= 0 {
			return errors.New("the api_id is a number")
		}
		acc.APIID = n
		if hash != "" {
			acc.APIHash = hash
		}
		if acc.APIHash == "" {
			return errors.New("enter the api_hash of the application too")
		}
	}
	return nil
}

func (s *Server) tgAccountCreate(c *echo.Context) error {
	ctx := c.Request().Context()
	acc := store.TelegramAccount{Phone: normalizePhone(c.FormValue("phone"))}
	page := func(status int, msg string) error {
		return render(c, status, views.TelegramAccount(s.settingsPage(c, "Download sources"),
			views.TGAccountPage{New: true, Account: acc, ConfigApp: s.configApp(), SuggestID: c.FormValue("api_id"), Error: msg}))
	}
	if err := s.tgAccountForm(c, &acc); err != nil {
		return page(http.StatusUnprocessableEntity, capitalizeFirst(err.Error())+".")
	}
	if acc.Phone == "" {
		return page(http.StatusUnprocessableEntity, "Enter the phone number of the account, with the country code.")
	}
	id, err := s.App.SaveTelegramAccount(ctx, acc)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return page(http.StatusUnprocessableEntity, "Another account already has that name.")
		}
		return err
	}
	s.Log.Info("telegram account added", "account", acc.Name, "by", currentUser(c).Username)
	s.componentsChanged(ctx, store.TableSources)
	return s.sendCode(c, id, acc.Phone)
}

func normalizePhone(p string) string {
	return strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(p))
}

func capitalizeFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// tgAccount loads the account of the :aid parameter.
func (s *Server) tgAccount(c *echo.Context) (store.TelegramAccount, error) {
	if s.B == nil || s.B.Telegram == nil {
		return store.TelegramAccount{}, echo.NewHTTPError(http.StatusServiceUnavailable, "telegram is not available")
	}
	acc, err := s.App.TelegramAccount(c.Request().Context(), paramInt(c, "aid"))
	if err != nil {
		return acc, echo.NewHTTPError(http.StatusNotFound, "no such Telegram account")
	}
	return acc, nil
}

func (s *Server) tgAccountPage(c *echo.Context) error {
	ctx := c.Request().Context()
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	_, byAccount, _ := s.telegramChannels(ctx)
	a := views.TGAccountPage{Account: acc, ConfigApp: s.configApp(), Channels: byAccount[acc.ID],
		Step: s.Sessions.GetString(ctx, sessTGStep+strconv.FormatInt(acc.ID, 10))}
	if a.Step == "" {
		name, state, err := s.tgSelf(ctx, acc.ID)
		switch {
		case err != nil:
			a.Error = err.Error()
		case state == "ok":
			a.Self = name
		case state == "creds":
			a.Error = "Enter the application of this account (api_id and api_hash) below."
		}
	}
	return render(c, http.StatusOK, views.TelegramAccount(s.settingsPage(c, "Download sources"), a))
}

func (s *Server) tgAccountUpdate(c *echo.Context) error {
	ctx := c.Request().Context()
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	if err := s.tgAccountForm(c, &acc); err != nil {
		return s.redirect(c, tgAccountURL(acc.ID), capitalizeFirst(err.Error())+".")
	}
	if _, err := s.App.SaveTelegramAccount(ctx, acc); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return s.redirect(c, tgAccountURL(acc.ID), "Another account already has that name.")
		}
		return err
	}
	s.B.Telegram.Reset(acc.ID)
	s.clearTGLogin(c, acc.ID)
	return s.redirect(c, tgAccountURL(acc.ID), "Saved.")
}

func (s *Server) tgCode(c *echo.Context) error {
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	phone := normalizePhone(c.FormValue("phone"))
	if phone == "" {
		return s.redirect(c, tgAccountURL(acc.ID), "Enter the phone number of the account, with the country code.")
	}
	if phone != acc.Phone {
		acc.Phone = phone
		if _, err := s.App.SaveTelegramAccount(c.Request().Context(), acc); err != nil {
			return err
		}
	}
	return s.sendCode(c, acc.ID, phone)
}

// sendCode asks Telegram for a login code and moves the account to the code step.
func (s *Server) sendCode(c *echo.Context, id int64, phone string) error {
	ctx := c.Request().Context()
	api := s.tgAPI(id)
	if api == nil {
		return s.redirect(c, tgAccountURL(id), "Telegram is not available.")
	}
	if !api.Configured() {
		return s.redirect(c, tgAccountURL(id), "Enter the application of this account (api_id and api_hash) first.")
	}
	hash, err := api.SendCode(ctx, phone)
	if err != nil {
		return s.redirect(c, tgAccountURL(id), "Telegram refused to send the code: "+err.Error())
	}
	key := strconv.FormatInt(id, 10)
	s.Sessions.Put(ctx, sessTGPhone+key, phone)
	s.Sessions.Put(ctx, sessTGHash+key, hash)
	s.Sessions.Put(ctx, sessTGStep+key, "code")
	return s.redirect(c, tgAccountURL(id), "Telegram sent a login code to the apps of this account.")
}

func (s *Server) tgSignIn(c *echo.Context) error {
	ctx := c.Request().Context()
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	key := strconv.FormatInt(acc.ID, 10)
	phone, hash := s.Sessions.GetString(ctx, sessTGPhone+key), s.Sessions.GetString(ctx, sessTGHash+key)
	if hash == "" {
		s.clearTGLogin(c, acc.ID)
		return s.redirect(c, tgAccountURL(acc.ID), "Ask for a new login code.")
	}
	err = s.tgAPI(acc.ID).SignIn(ctx, phone, strings.TrimSpace(c.FormValue("code")), hash)
	switch {
	case errors.Is(err, telegram.ErrPasswordNeeded):
		s.Sessions.Put(ctx, sessTGStep+key, "password")
		return s.redirect(c, tgAccountURL(acc.ID), "This account has two-step verification: enter its password.")
	case err != nil:
		return s.redirect(c, tgAccountURL(acc.ID), "Login failed: "+err.Error())
	}
	return s.loggedIn(c, acc)
}

func (s *Server) tgPassword(c *echo.Context) error {
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	if err := s.tgAPI(acc.ID).Password(c.Request().Context(), c.FormValue("password")); err != nil {
		return s.redirect(c, tgAccountURL(acc.ID), "Wrong password: "+err.Error())
	}
	return s.loggedIn(c, acc)
}

func (s *Server) loggedIn(c *echo.Context, acc store.TelegramAccount) error {
	s.clearTGLogin(c, acc.ID)
	s.Log.Info("telegram account logged in", "account", acc.Name, "by", currentUser(c).Username)
	// Channels that failed without their account are read again.
	s.componentsChanged(c.Request().Context(), store.TableSources)
	return s.redirect(c, tgAccountURL(acc.ID), "Logged in.")
}

func (s *Server) clearTGLogin(c *echo.Context, id int64) {
	ctx := c.Request().Context()
	key := strconv.FormatInt(id, 10)
	for _, k := range []string{sessTGPhone, sessTGHash, sessTGStep} {
		s.Sessions.Remove(ctx, k+key)
	}
}

func (s *Server) tgLogout(c *echo.Context) error {
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	s.clearTGLogin(c, acc.ID)
	if err := s.tgAPI(acc.ID).LogOut(c.Request().Context()); err != nil && !errors.Is(err, telegram.ErrNotAuthorized) {
		return s.redirect(c, tgAccountURL(acc.ID), "Logout: "+err.Error())
	}
	s.B.Telegram.Reset(acc.ID)
	s.Log.Info("telegram account logged out", "account", acc.Name, "by", currentUser(c).Username)
	return s.redirect(c, tgAccountURL(acc.ID), "Logged out; the session file was deleted.")
}

func (s *Server) tgDelete(c *echo.Context) error {
	ctx := c.Request().Context()
	acc, err := s.tgAccount(c)
	if err != nil {
		return err
	}
	_, byAccount, err := s.telegramChannels(ctx)
	if err != nil {
		return err
	}
	if n := len(byAccount[acc.ID]); n > 0 {
		return s.redirect(c, tgAccountURL(acc.ID), fmt.Sprintf("%s still reads %d channels: delete them or move them to another account first.", acc.Name, n))
	}
	s.clearTGLogin(c, acc.ID)
	if err := s.B.Telegram.Remove(ctx, acc.ID); err != nil {
		return s.redirect(c, tgAccountURL(acc.ID), "Logout: "+err.Error())
	}
	if err := s.App.DeleteTelegramAccount(ctx, acc.ID); err != nil {
		return err
	}
	s.Log.Info("telegram account deleted", "account", acc.Name, "by", currentUser(c).Username)
	s.componentsChanged(ctx, store.TableSources)
	return s.redirect(c, "/settings/sources/telegram", acc.Name+" deleted.")
}
