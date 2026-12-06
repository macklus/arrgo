// Package web es la aplicación web: Echo v5 + sesiones scs en SQLite + CSRF + vistas templ/HTMX.
//
// Rutas:
//   - /setup          asistente de primer arranque (crea el admin; solo si no hay usuarios)
//   - /login, /logout sesión por cookie (HttpOnly, SameSite=Lax, Secure si hay TLS)
//   - /               UI (requiere sesión); fragmentos HTMX bajo /ui/*
//   - /events         SSE para progreso de cola y avisos en vivo
//   - /api/v1/*       API REST con X-Api-Key (token por usuario) — sin cookie ni CSRF
package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/alexedwards/scs/v2"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"github.com/jpandres/arrgo/internal/auth"
	"github.com/jpandres/arrgo/internal/web/views"
)

const sessUserID = "uid"
const sessRole = "role"

type Server struct {
	E        *echo.Echo
	Sessions *scs.SessionManager
	App      *sql.DB // app.db escritura
	AppR     *sql.DB // app.db lectura
	Version  string
}

type Options struct {
	App, AppR    *sql.DB
	SecureCookie bool // true detrás de HTTPS
	Version      string
}

func New(o Options) *Server {
	sm := scs.New()
	sm.Store = &SQLiteStore{W: o.App, R: o.AppR}
	sm.Lifetime = 30 * 24 * time.Hour
	sm.IdleTimeout = 7 * 24 * time.Hour
	sm.Cookie.Name = "arrgo_session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Secure = o.SecureCookie

	s := &Server{E: echo.New(), Sessions: sm, App: o.App, AppR: o.AppR, Version: o.Version}
	e := s.E
	e.Use(middleware.Recover())
	e.Use(middleware.RequestLogger())
	e.Use(middleware.Secure())
	e.Use(middleware.Gzip())

	// API: token por usuario, sin sesión ni CSRF.
	api := e.Group("/api/v1", s.requireAPIToken)
	api.GET("/health", func(c *echo.Context) error { return c.JSON(http.StatusOK, map[string]string{"status": "ok"}) })
	// TODO: /movies, /series, /wanted, /queue, /history, /search, /sources, /requests

	// UI: sesión + CSRF (token en campo _csrf o cabecera X-CSRF-Token, que HTMX envía con hx-headers).
	ui := e.Group("", echo.WrapMiddleware(sm.LoadAndSave), middleware.CSRFWithConfig(middleware.CSRFConfig{
		TokenLookup:    "form:_csrf,header:X-CSRF-Token",
		CookieName:     "arrgo_csrf",
		CookieHTTPOnly: true,
		CookieSameSite: http.SameSiteLaxMode,
		CookieSecure:   o.SecureCookie,
	}))
	ui.GET("/static/*", echo.WrapHandler(http.StripPrefix("/static/", http.FileServerFS(views.Static))))
	ui.GET("/setup", s.setupForm)
	ui.POST("/setup", s.setupSubmit)
	ui.GET("/login", s.loginForm)
	ui.POST("/login", s.loginSubmit)
	ui.POST("/logout", s.logout)

	app := ui.Group("", s.requireUser(auth.RoleViewer))
	app.GET("/", s.home)
	// TODO: /movies, /series, /music, /books, /wanted, /queue, /history, /requests, /events (SSE)
	admin := ui.Group("/settings", s.requireUser(auth.RoleAdmin))
	admin.GET("", s.settings)
	// TODO: perfiles, carpetas raíz, fuentes, clientes, media servers, usuarios, tokens de API

	return s
}

func render(c *echo.Context, status int, comp templ.Component) error {
	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	c.Response().WriteHeader(status)
	return comp.Render(c.Request().Context(), c.Response())
}

func csrf(c *echo.Context) string {
	v, _ := c.Get(middleware.DefaultCSRFConfig.ContextKey).(string)
	return v
}

// --- middleware ---

func (s *Server) requireUser(min auth.Role) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			ctx := c.Request().Context()
			if s.Sessions.GetInt64(ctx, sessUserID) == 0 {
				if s.noUsers(ctx) {
					return c.Redirect(http.StatusSeeOther, "/setup")
				}
				return c.Redirect(http.StatusSeeOther, "/login")
			}
			if !auth.Role(s.Sessions.GetString(ctx, sessRole)).Can(min) {
				return echo.ErrForbidden
			}
			return next(c)
		}
	}
}

func (s *Server) requireAPIToken(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if c.Request().URL.Path == "/api/v1/health" {
			return next(c)
		}
		tok := c.Request().Header.Get("X-Api-Key")
		if tok == "" {
			return echo.ErrUnauthorized
		}
		var uid int64
		err := s.AppR.QueryRowContext(c.Request().Context(),
			`SELECT t.user_id FROM api_tokens t JOIN users u ON u.id = t.user_id
			 WHERE t.token_hash = ? AND u.disabled = 0`, auth.HashToken(tok)).Scan(&uid)
		if err != nil {
			return echo.ErrUnauthorized
		}
		c.Set("uid", uid)
		return next(c)
	}
}

func (s *Server) noUsers(ctx context.Context) bool {
	var n int
	s.AppR.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n == 0
}

// --- handlers ---

func (s *Server) setupForm(c *echo.Context) error {
	if !s.noUsers(c.Request().Context()) {
		return c.Redirect(http.StatusSeeOther, "/login")
	}
	return render(c, http.StatusOK, views.Setup(csrf(c), ""))
}

func (s *Server) setupSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if !s.noUsers(ctx) {
		return echo.ErrForbidden
	}
	user, pw := strings.TrimSpace(c.FormValue("username")), c.FormValue("password")
	if user == "" || len(pw) < 10 {
		return render(c, http.StatusUnprocessableEntity, views.Setup(csrf(c), "Usuario obligatorio y contraseña de 10 caracteres o más"))
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	res, err := s.App.ExecContext(ctx, `INSERT INTO users(username, password_hash, role) VALUES (?, ?, 'admin')`, user, hash)
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	return s.startSession(c, id, auth.RoleAdmin)
}

func (s *Server) loginForm(c *echo.Context) error {
	return render(c, http.StatusOK, views.Login(csrf(c), ""))
}

func (s *Server) loginSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	user, pw := c.FormValue("username"), c.FormValue("password")
	var id int64
	var hash, role string
	err := s.AppR.QueryRowContext(ctx,
		`SELECT id, password_hash, role FROM users WHERE username = ? AND disabled = 0`, user).Scan(&id, &hash, &role)
	ok := false
	if err == nil {
		ok, _ = auth.CheckPassword(pw, hash)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !ok {
		time.Sleep(500 * time.Millisecond) // frena fuerza bruta; TODO: limitador por IP
		return render(c, http.StatusUnauthorized, views.Login(csrf(c), "Usuario o contraseña incorrectos"))
	}
	s.App.ExecContext(ctx, `UPDATE users SET last_login_at = unixepoch() WHERE id = ?`, id)
	return s.startSession(c, id, auth.Role(role))
}

func (s *Server) startSession(c *echo.Context, uid int64, role auth.Role) error {
	ctx := c.Request().Context()
	if err := s.Sessions.RenewToken(ctx); err != nil { // evita fijación de sesión
		return err
	}
	s.Sessions.Put(ctx, sessUserID, uid)
	s.Sessions.Put(ctx, sessRole, string(role))
	return c.Redirect(http.StatusSeeOther, "/")
}

func (s *Server) logout(c *echo.Context) error {
	if err := s.Sessions.Destroy(c.Request().Context()); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, "/login")
}

func (s *Server) home(c *echo.Context) error {
	return render(c, http.StatusOK, views.Home(csrf(c), s.Sessions.GetString(c.Request().Context(), sessRole)))
}

func (s *Server) settings(c *echo.Context) error {
	return c.String(http.StatusOK, "TODO: ajustes")
}
