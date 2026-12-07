package web

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/auth"
	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Access modes and setup steps, kept in the settings table.
const (
	SettingAuthMode  = "auth.mode"  // users | open
	SettingSetupStep = "setup.step" // access | language | library | done

	// SettingLanguage is the library language (TMDB code, e.g. es-ES; "" = provider default).
	SettingLanguage = "metadata.language"
	// SettingForceLanguage forces folder and file names to that language: all | new.
	SettingForceLanguage = "library.force_language"

	AuthUsers = "users" // a login is required; one administrator, other users are not admins
	AuthOpen  = "open"  // no login: whoever reaches arrgo is the administrator

	stepAccess   = "access"
	stepLanguage = "language"
	stepLibrary  = "library"
	stepDone     = "done"
)

// openUser is who browses arrgo when login is off.
var openUser = store.User{ID: 0, Username: "admin", Role: string(auth.RoleAdmin)}

// authMode returns users, open, or "" before the first setup step. Installs from before the
// setup wizard, which have users, require a login.
func (s *Server) authMode(ctx context.Context) string {
	if m := s.App.Setting(ctx, SettingAuthMode, ""); m != "" {
		return m
	}
	if !s.noUsers(ctx) {
		return AuthUsers
	}
	return ""
}

// setupStep is where the setup wizard is.
func (s *Server) setupStep(ctx context.Context) string {
	if st := s.App.Setting(ctx, SettingSetupStep, ""); st != "" {
		return st
	}
	if !s.noUsers(ctx) {
		return stepDone
	}
	return stepAccess
}

func setupPath(step string) string {
	switch step {
	case stepAccess:
		return "/setup"
	case stepLanguage:
		return "/setup/language"
	case stepLibrary:
		return "/setup/library"
	}
	return "/"
}

// --- step 1: access ---

func (s *Server) setupForm(c *echo.Context) error {
	if st := s.setupStep(c.Request().Context()); st != stepAccess {
		return c.Redirect(http.StatusSeeOther, setupPath(st))
	}
	return render(c, http.StatusOK, views.SetupAccess(s.page(c, "Welcome to arrgo"), views.SetupAccessForm{RequireLogin: true}))
}

func (s *Server) setupSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if s.setupStep(ctx) != stepAccess {
		return echo.ErrForbidden
	}
	f := views.SetupAccessForm{RequireLogin: formBool(c, "require_login"), Username: strings.TrimSpace(c.FormValue("username"))}
	if !f.RequireLogin {
		if err := s.App.SetSetting(ctx, SettingAuthMode, AuthOpen); err != nil {
			return err
		}
		if err := s.App.SetSetting(ctx, SettingSetupStep, stepLanguage); err != nil {
			return err
		}
		s.Log.Info("setup: open access, no login")
		return c.Redirect(http.StatusSeeOther, setupPath(stepLanguage))
	}
	pw := c.FormValue("password")
	switch {
	case f.Username == "":
		f.Error = "The administrator needs a username."
	case len(pw) < MinPasswordLen:
		f.Error = "The password needs at least 10 characters."
	case pw != c.FormValue("confirm"):
		f.Error = "The passwords do not match."
	}
	if f.Error != "" {
		return render(c, http.StatusUnprocessableEntity, views.SetupAccess(s.page(c, "Welcome to arrgo"), f))
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	id, err := s.App.CreateFirstAdmin(ctx, f.Username, hash)
	if err != nil {
		return echo.ErrForbidden
	}
	if err := s.App.SetSetting(ctx, SettingAuthMode, AuthUsers); err != nil {
		return err
	}
	if err := s.App.SetSetting(ctx, SettingSetupStep, stepLanguage); err != nil {
		return err
	}
	s.Log.Info("setup: administrator created", "user", f.Username)
	return s.startSessionTo(c, id, setupPath(stepLanguage))
}

// --- step 2: library language ---

func (s *Server) setupLanguageForm(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepLanguage); !ok {
		return err
	}
	f := s.languageForm(c.Request().Context())
	if f.Force == "" {
		f.Force = views.ForceNew
	}
	return render(c, http.StatusOK, views.SetupLanguage(s.page(c, "Library language"), f))
}

func (s *Server) setupLanguageSubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if ok, err := s.setupAdmin(c, stepLanguage); !ok {
		return err
	}
	if err := s.saveLanguage(c); err != nil {
		return err
	}
	if err := s.App.SetSetting(ctx, SettingSetupStep, stepLibrary); err != nil {
		return err
	}
	return c.Redirect(http.StatusSeeOther, setupPath(stepLibrary))
}

// languageForm reads the stored language choice.
func (s *Server) languageForm(ctx context.Context) views.LanguageForm {
	return views.LanguageForm{Language: s.App.Setting(ctx, SettingLanguage, ""), Force: s.App.Setting(ctx, SettingForceLanguage, "")}
}

// saveLanguage stores the language fields of a form (setup or Settings → General).
func (s *Server) saveLanguage(c *echo.Context) error {
	ctx := c.Request().Context()
	lang := strings.TrimSpace(c.FormValue("language"))
	known := lang == ""
	for _, l := range views.Languages {
		known = known || l.Code == lang
	}
	if !known {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown language")
	}
	force := c.FormValue("force_language")
	if force != views.ForceAll {
		force = views.ForceNew
	}
	if err := s.App.SetSetting(ctx, SettingLanguage, lang); err != nil {
		return err
	}
	return s.App.SetSetting(ctx, SettingForceLanguage, force)
}

// --- step 3: library folders ---

var setupKinds = []struct {
	Kind  core.MediaKind
	Label string
	Hint  string
}{
	{core.KindMovie, "Movies", "One folder per movie"},
	{core.KindTV, "TV", "One folder per series, then seasons"},
	{core.KindMusic, "Music", "Artist / album folders"},
	{core.KindBook, "Books", "Author / book folders"},
}

// setupAdmin lets steps after the first through: anyone in open mode, the administrator with
// a login otherwise.
func (s *Server) setupAdmin(c *echo.Context, step string) (bool, error) {
	ctx := c.Request().Context()
	if s.setupStep(ctx) != step {
		return false, c.Redirect(http.StatusSeeOther, setupPath(s.setupStep(ctx)))
	}
	if s.authMode(ctx) == AuthOpen {
		return true, nil
	}
	u, err := s.App.UserByID(ctx, s.Sessions.GetInt64(ctx, sessUserID))
	if err != nil || u.Disabled || u.Role != string(auth.RoleAdmin) {
		return false, c.Redirect(http.StatusSeeOther, "/login")
	}
	return true, nil
}

func (s *Server) setupLibraryForm(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepLibrary); !ok {
		return err
	}
	roots, _ := s.App.RootFolders(c.Request().Context(), "")
	f := views.SetupLibraryForm{Monitor: true}
	for _, k := range setupKinds {
		row := views.SetupFolder{Kind: string(k.Kind), Label: k.Label, Hint: k.Hint, Path: "/data/media/" + kindPaths[k.Kind]}
		for _, r := range roots {
			if r.Kind == k.Kind {
				row.Path = r.Path
				break
			}
		}
		f.Folders = append(f.Folders, row)
	}
	return render(c, http.StatusOK, views.SetupLibrary(s.page(c, "Your library"), f))
}

func (s *Server) setupLibrarySubmit(c *echo.Context) error {
	ctx := c.Request().Context()
	if ok, err := s.setupAdmin(c, stepLibrary); !ok {
		return err
	}
	if c.FormValue("skip") == "" {
		roots, _ := s.App.RootFolders(ctx, "")
		profiles, _ := s.App.Profiles(ctx)
		f := views.SetupLibraryForm{Monitor: formBool(c, "monitor")}
		var save []store.RootFolder
		failed := false
		for _, k := range setupKinds {
			row := views.SetupFolder{Kind: string(k.Kind), Label: k.Label, Hint: k.Hint,
				Path: strings.TrimRight(strings.TrimSpace(c.FormValue("path_"+string(k.Kind))), "/")}
			if row.Path != "" {
				r := store.RootFolder{Kind: k.Kind, Path: filepath.Clean(row.Path)}
				if err := r.Writable(); err != nil {
					row.Error, failed = err.Error(), true
				} else {
					row.OK = "Found"
					for _, ex := range roots {
						if ex.Kind == k.Kind {
							r.ID, r.ProfileID = ex.ID, ex.ProfileID // the seeded folder of this kind is replaced
							break
						}
					}
					if r.ProfileID == 0 {
						for _, p := range profiles {
							if p.Kind == string(k.Kind) {
								r.ProfileID = p.ID
								break
							}
						}
					}
					save = append(save, r)
				}
			}
			f.Folders = append(f.Folders, row)
		}
		if failed {
			f.Error = "Fix the folders marked below, leave them empty, or skip this step."
			return render(c, http.StatusUnprocessableEntity, views.SetupLibrary(s.page(c, "Your library"), f))
		}
		for _, r := range save {
			if _, err := s.App.SaveRootFolder(ctx, r); err != nil {
				return err
			}
		}
		if err := s.App.SetSetting(ctx, "scan.monitor_found", boolText(f.Monitor)); err != nil {
			return err
		}
		if s.B != nil && s.B.AfterSetup != nil && len(save) > 0 {
			go s.B.AfterSetup(context.WithoutCancel(ctx))
			msg := "Setup complete: your library folders are being scanned (see Settings → Library tools)."
			if s.languageForm(ctx).Force == views.ForceAll {
				msg += " Existing files are then renamed to the library language: refresh Plex or Jellyfin once it ends."
			}
			s.flash(c, msg)
		}
	}
	if err := s.App.SetSetting(ctx, SettingSetupStep, stepDone); err != nil {
		return err
	}
	s.Log.Info("setup finished")
	return c.Redirect(http.StatusSeeOther, "/")
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
