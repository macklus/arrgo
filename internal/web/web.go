// Package web is the web application: Echo v5 + scs sessions in SQLite + CSRF + templ/HTMX views.
//
// Routes:
//   - /setup          first-run wizard (creates the admin; only while there are no users)
//   - /login, /logout cookie session (HttpOnly, SameSite=Lax, Secure behind TLS)
//   - /               UI (requires a session); HTMX fragments under /ui/*
//   - /events         SSE for queue progress and live notices
//   - /api/v1/*       REST API with X-Api-Key (per-user token), no cookie and no CSRF
package web

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/macklus/arrgo/internal/kit/pack"

	"github.com/a-h/templ"
	"github.com/alexedwards/scs/v2"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/kit/events"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

const (
	sessUserID = "uid"
	sessPwTag  = "pw" // pwTag of the user when the session started
	ctxUser    = "user"
	csrfKey    = "csrf"
)

// Server holds the HTTP handler and its dependencies.
type Server struct {
	E        *echo.Echo
	Sessions *scs.SessionManager
	App      store.App
	Events   *events.Hub
	Limiter  *LoginLimiter
	Log      *slog.Logger
	Version  string

	// B holds the services the pages drive (engine, indexer, registry...).
	B *Backend
	// OnComponentsChanged is called after sources, clients, media servers or notifiers change.
	OnComponentsChanged func(table string)

	settingsSections []views.Link
	lang             atomic.Value // the library language (string), see views.LibraryLanguage
	allowedHosts     []string
	trustsProxies    bool   // trusted_proxies is set: X-Forwarded-For gives the real client
	setupCode        string // asked by the setup from clients not directly on the local network
	// UserLimiter counts failed logins per username (behind a proxy every client may share
	// one address).
	UserLimiter *LoginLimiter
	// hashing bounds the password checks running at once (argon2id takes 64 MiB each).
	hashing chan struct{}
}

// Options are the dependencies of the web server.
type Options struct {
	App          store.App
	SecureCookie bool // true behind HTTPS
	Version      string
	Log          *slog.Logger
	Events       *events.Hub   // nil = a private hub
	Limiter      *LoginLimiter // nil = 10 failures per 15 minutes
	Backend      *Backend      // nil = pages without services (tests)
	// BaseURL and AllowedHosts are the host names arrgo is reached under besides IPs and
	// local names (checked when there is no login). TrustedProxies may set X-Forwarded-For.
	BaseURL        string
	AllowedHosts   []string
	TrustedProxies []string
}

// New builds the server and its routes.
func New(o Options) *Server {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	sm := scs.New()
	sm.Store = &SQLiteStore{W: o.App.W, R: o.App.R}
	// No idle timeout: with one, scs rewrites the session row on every request (a disk write
	// per page view and per HTMX poll).
	sm.Lifetime = 30 * 24 * time.Hour
	sm.Cookie.Name = "arrgo_session"
	sm.Cookie.HttpOnly = true
	sm.Cookie.SameSite = http.SameSiteLaxMode
	sm.Cookie.Secure = o.SecureCookie

	if o.Events == nil {
		o.Events = events.New()
	}
	if o.Limiter == nil {
		o.Limiter = NewLoginLimiter(10, 15*time.Minute)
	}
	if o.Backend == nil {
		o.Backend = &Backend{}
	}
	s := &Server{E: echo.New(), Sessions: sm, App: o.App, Events: o.Events, Limiter: o.Limiter, Log: o.Log, Version: o.Version, B: o.Backend}
	s.settingsSections = []views.Link{
		// General groups the settings set once and rarely touched again: its pages show a
		// tab bar of their own (views.pageNav).
		{Href: "/settings/general", Title: "General", Sub: []views.Link{
			{Href: "/settings/general", Title: "General"},
			{Href: "/settings/profiles", Title: "Quality profiles"},
			{Href: "/settings/lists", Title: "Import lists"},
			{Href: "/settings/exclusions", Title: "Exclusions"},
			{Href: "/settings/parsing", Title: "Parsing"},
			{Href: "/settings/users", Title: "Users"},
		}},
		{Href: "/settings/roots", Title: "Root folders"},
		{Href: "/settings/providers", Title: "Metadata providers"},
		{Href: "/settings/sources", Title: "Download sources"},
		{Href: "/settings/clients", Title: "Download clients"},
		{Href: "/settings/mediaservers", Title: "Media servers"},
		{Href: "/settings/packs", Title: "Packs"},
		{Href: "/settings/notifiers", Title: "Notifications"},
		{Href: "/settings/health", Title: "Health"},
		{Href: "/settings/backups", Title: "Backups"},
		{Href: "/library", Title: "Library tools"},
	}
	views.SettingsSections = s.settingsSections
	// The library language, kept in memory: every title shown asks it (views.DisplayTitle).
	s.lang.Store(o.App.Setting(context.Background(), SettingLanguage, ""))
	views.LibraryLanguage = func() string { l, _ := s.lang.Load().(string); return l }
	e := s.E
	s.allowedHosts = allowedHostList(o.BaseURL, o.AllowedHosts)
	s.hashing = make(chan struct{}, 2)
	e.IPExtractor = ipExtractor(o.TrustedProxies)
	for _, t := range o.TrustedProxies {
		if strings.TrimSpace(t) != "" {
			s.trustsProxies = true
		}
	}
	s.UserLimiter = NewLoginLimiter(20, 15*time.Minute)
	s.setupCode = newSetupCode()
	if s.setupStep(context.Background()) != stepDone {
		s.Log.Warn("first-run setup: open arrgo from your local network; through a proxy or from elsewhere it asks for this setup code",
			"setup_code", s.setupCode)
	}
	e.HTTPErrorHandler = s.errorHandler
	e.Use(middleware.Recover())
	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		// The path only: query strings may carry API keys (?apikey=).
		LogStatus: true, LogURIPath: true, LogMethod: true, LogLatency: true,
		LogValuesFunc: func(c *echo.Context, v middleware.RequestLoggerValues) error {
			s.Log.Debug("http", "method", v.Method, "path", v.URIPath, "status", v.Status, "latency", v.Latency)
			return nil
		},
	}))
	// Forms and API bodies are small; only an uploaded index pack is big (compressed, at most
	// the uncompressed limit of a pack). Without a limit a client could send gigabytes before
	// the login is even checked.
	// The large limit only for an administrator's pack upload, checked before a byte of the
	// body is read: anyone else gets the small one.
	bigUpload := func(c *echo.Context) bool {
		return c.Request().URL.Path == "/settings/packs/import" && s.adminRequest(c)
	}
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{LimitBytes: 4 << 20, Skipper: bigUpload}))
	e.Use(middleware.BodyLimitWithConfig(middleware.BodyLimitConfig{LimitBytes: pack.MaxPackBytes,
		Skipper: func(c *echo.Context) bool { return !bigUpload(c) }}))
	// Content-Security-Policy: scripts only from arrgo's own files (no inline scripts or
	// handlers, no eval: htmx runs with allowEval off), images also from the providers.
	// Inline styles stay allowed (the design uses them). HSTS when cookies are secure (HTTPS).
	sec := middleware.DefaultSecureConfig
	sec.ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' https: http: data:; connect-src 'self'; font-src 'self' data:; object-src 'none'; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'self'"
	sec.ReferrerPolicy = "same-origin"
	if o.SecureCookie {
		sec.HSTSMaxAge = 365 * 24 * 3600
	}
	e.Use(middleware.SecureWithConfig(sec))
	e.Use(middleware.GzipWithConfig(middleware.GzipConfig{
		Skipper: func(c *echo.Context) bool { return c.Request().URL.Path == "/events" },
	}))

	// API: per-user token, no session and no CSRF.
	api := e.Group("/api/v1")
	api.GET("/health", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok", "version": s.Version})
	})
	apiAuth := api.Group("", s.requireAPIToken)
	apiAuth.GET("/me", s.apiMe)
	s.apiRoutes(apiAuth)

	// UI: session + CSRF (token in the _csrf field or the X-CSRF-Token header, which HTMX sends through hx-headers).
	ui := e.Group("", echo.WrapMiddleware(sm.LoadAndSave), middleware.CSRFWithConfig(middleware.CSRFConfig{
		TokenLookup:    "form:_csrf,header:X-CSRF-Token",
		ContextKey:     csrfKey,
		CookieName:     "arrgo_csrf",
		CookiePath:     "/",
		CookieHTTPOnly: true,
		CookieSameSite: http.SameSiteLaxMode,
		CookieSecure:   o.SecureCookie,
		ErrorHandler: func(c *echo.Context, err error) error {
			return echo.NewHTTPError(http.StatusForbidden, "invalid or missing CSRF token")
		},
	}))
	// Static files outside the session group: they never load or save a session.
	staticFS, _ := fs.Sub(views.Static, "static")
	if dir := os.Getenv("ARRGO_DEV_STATIC_DIR"); dir != "" {
		if _, err := os.Stat(filepath.Join(dir, "arrgo.css")); err == nil {
			staticFS = os.DirFS(dir) // dev container: CSS/JS edits show on a browser refresh
		} else {
			o.Log.Warn("ARRGO_DEV_STATIC_DIR has no arrgo.css: using the built-in files", "dir", dir)
		}
	}
	e.GET("/static/*", echo.WrapHandler(http.StripPrefix("/static/", http.FileServerFS(staticFS))))
	ui.GET("/setup", s.setupForm, s.localOnly)
	ui.POST("/setup/code", s.setupCodeSubmit)
	ui.POST("/setup", s.setupSubmit, s.localOnly)
	ui.GET("/setup/language", s.setupLanguageForm, s.localOnly)
	ui.POST("/setup/language", s.setupLanguageSubmit, s.localOnly)
	ui.GET("/setup/github", s.setupGitHubForm, s.localOnly)
	ui.POST("/setup/github", s.setupGitHubSubmit, s.localOnly)
	ui.GET("/setup/catalogs", s.setupCatalogsForm, s.localOnly)
	ui.POST("/setup/catalogs", s.setupCatalogsSubmit, s.localOnly)
	ui.GET("/setup/library", s.setupLibraryForm, s.localOnly)
	ui.POST("/setup/library", s.setupLibrarySubmit, s.localOnly)
	ui.GET("/setup/naming", s.setupNamingPreview, s.localOnly)
	ui.GET("/setup/browse", s.setupBrowse, s.localOnly)
	ui.GET("/setup/progress", s.setupProgress, s.localOnly)
	ui.GET("/login", s.loginForm)
	ui.POST("/login", s.loginSubmit)
	ui.POST("/logout", s.logout)

	app := ui.Group("", s.requireUser(auth.RoleViewer))
	app.GET("/", s.home)
	app.GET("/events", s.sse)
	app.GET("/search", s.search)
	app.GET("/ui/search", s.searchLive)
	app.GET("/ui/search/group", s.searchGroup)
	app.GET("/available", s.availablePage)
	app.GET("/available/group", s.availableGroup)
	acct := app.Group("/account", s.needAccount)
	acct.GET("", s.account)
	acct.POST("/password", s.accountPassword)
	acct.POST("/tokens", s.tokenCreate)
	acct.POST("/tokens/:id/delete", s.tokenDelete)
	s.uiRoutes(app)
	user := ui.Group("", s.requireUser(auth.RoleUser))
	adminUI := ui.Group("", s.requireUser(auth.RoleAdmin))
	adminUI.POST("/search/add", s.searchAdd)
	// Every user may download from the Available page (owner's decision, 2026-12-20).
	app.POST("/available/:id/download", s.availableDownload)
	app.POST("/available/:id/series", s.availableSeries)
	s.libraryRoutes(app, user, adminUI)
	s.activityRoutes(app, user, adminUI)
	s.libraryToolRoutes(app, adminUI)
	s.tvRoutes(user, adminUI)
	s.requestRoutes(app, user, adminUI, apiAuth)

	admin := ui.Group("/settings", s.requireUser(auth.RoleAdmin))
	s.settingsRoutes(admin)
	s.componentRoutes(admin)
	s.systemRoutes(admin, apiAuth)
	s.telegramRoutes(admin)
	s.providerRoutes(admin)
	s.packRoutes(admin)
	s.calendarRoutes(app, user, apiAuth)
	// Admin only: the links it serves are the sources' own, with their API keys and passkeys.
	apiAuth.GET("/newznab/api", s.newznab, apiRole(auth.RoleAdmin))
	admin.GET("/exclusions", s.exclusionsPage)
	admin.POST("/exclusions/:id/delete", s.exclusionDelete)
	admin.GET("/parsing", s.parsingPage)
	admin.POST("/parsing", s.parsingSave)
	admin.POST("/parsing/:id", s.parsingSave)
	admin.POST("/parsing/:id/toggle", s.parsingToggle)
	admin.POST("/parsing/:id/delete", s.parsingDelete)
	admin.POST("/lists/sync", s.listsSync)

	return s
}

// ServeHTTP makes Server an http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.E.ServeHTTP(w, r) }

func render(c *echo.Context, status int, comp templ.Component) error {
	c.Response().Header().Set(echo.HeaderContentType, echo.MIMETextHTMLCharsetUTF8)
	c.Response().WriteHeader(status)
	return comp.Render(c.Request().Context(), c.Response())
}

func csrfToken(c *echo.Context) string {
	v, _ := c.Get(csrfKey).(string)
	return v
}

// page builds the common data every full page needs.
func (s *Server) page(c *echo.Context, title string) views.Page {
	p := views.Page{Title: title, CSRF: csrfToken(c), Version: s.Version, Path: c.Request().URL.Path}
	if u, ok := c.Get(ctxUser).(store.User); ok {
		p.User, p.Role = u.Username, u.Role
		p.Open = u.ID == 0
	}
	if roots, err := s.App.RootFolders(c.Request().Context(), ""); err == nil && len(roots) > 0 {
		p.Kinds = map[string]bool{}
		for _, r := range roots {
			p.Kinds[string(r.Kind)] = true
		}
	}
	return p
}

func currentUser(c *echo.Context) store.User {
	u, _ := c.Get(ctxUser).(store.User)
	return u
}

// --- middleware ---

func (s *Server) requireUser(min auth.Role) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			ctx := c.Request().Context()
			if st := s.setupStep(ctx); st != stepDone {
				return c.Redirect(http.StatusSeeOther, setupPath(st))
			}
			if s.authMode(ctx) == AuthOpen {
				// No login: whoever reaches arrgo is the administrator, so only from the local
				// network and under a known host name (DNS rebinding).
				if err := s.openOK(c); err != nil {
					return err
				}
				c.Set(ctxUser, openUser)
				return next(c)
			}
			u, ok := s.sessionUser(ctx)
			if !ok {
				return c.Redirect(http.StatusSeeOther, "/login")
			}
			if !auth.Role(u.Role).Can(min) {
				return echo.ErrForbidden
			}
			c.Set(ctxUser, u)
			return next(c)
		}
	}
}

// adminRequest reports whether a request comes from an administrator, reading its session
// cookie itself (it runs before the session middleware): an open instance's local client, or
// a session of an admin user.
func (s *Server) adminRequest(c *echo.Context) bool {
	ctx := c.Request().Context()
	if s.setupStep(ctx) != stepDone {
		return false
	}
	if s.authMode(ctx) == AuthOpen {
		return s.openOK(c) == nil
	}
	ck, err := c.Request().Cookie(s.Sessions.Cookie.Name)
	if err != nil {
		return false
	}
	sctx, err := s.Sessions.Load(ctx, ck.Value)
	if err != nil {
		return false
	}
	u, ok := s.sessionUser(sctx)
	return ok && auth.Role(u.Role).Can(auth.RoleAdmin)
}

func (s *Server) requireAPIToken(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		tok := c.Request().Header.Get("X-Api-Key")
		if tok == "" {
			tok = c.QueryParam("apikey")
		}
		if tok == "" {
			if s.authMode(c.Request().Context()) == AuthOpen {
				if err := s.openOK(c); err != nil {
					return err
				}
				if crossSite(c.Request()) {
					return echo.NewHTTPError(http.StatusForbidden, "cross-site API request refused: send an API key")
				}
				c.Set(ctxUser, openUser) // no login: the API is open too
				return next(c)
			}
			return echo.ErrUnauthorized
		}
		u, err := s.App.UserByTokenHash(c.Request().Context(), auth.HashToken(tok))
		if err != nil {
			return echo.ErrUnauthorized
		}
		c.Set(ctxUser, u)
		return next(c)
	}
}

// apiRole guards API routes by role.
func apiRole(min auth.Role) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			if !auth.Role(currentUser(c).Role).Can(min) {
				return echo.ErrForbidden
			}
			return next(c)
		}
	}
}

func (s *Server) noUsers(ctx context.Context) bool {
	n, err := s.App.CountUsers(ctx)
	return err == nil && n == 0
}

// errorHandler renders JSON for the API and a plain HTML page for the UI.
func (s *Server) errorHandler(c *echo.Context, err error) {
	if r, _ := echo.UnwrapResponse(c.Response()); r != nil && r.Committed {
		return
	}
	code := http.StatusInternalServerError
	msg := http.StatusText(code)
	var he *echo.HTTPError
	var sc echo.HTTPStatusCoder
	switch {
	case errors.As(err, &he):
		code = he.Code
		msg = he.Message
		if msg == "" {
			msg = http.StatusText(code)
		}
	case errors.As(err, &sc) && sc.StatusCode() != 0:
		code = sc.StatusCode()
		msg = http.StatusText(code)
	case errors.Is(err, core.ErrNotFound):
		code, msg = http.StatusNotFound, "not found"
	}
	if code >= 500 {
		s.Log.Error("request failed", "method", c.Request().Method, "path", c.Request().URL.Path, "err", err)
	}
	if strings.HasPrefix(c.Request().URL.Path, "/api/") {
		_ = c.JSON(code, map[string]string{"error": msg})
		return
	}
	_ = render(c, code, views.ErrorPage(s.page(c, http.StatusText(code)), code, msg))
}
