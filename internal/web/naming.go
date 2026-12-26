package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media/naming"
	"github.com/macklus/arrgo/internal/web/views"
)

// namingRow is the pattern row of a kind: the pattern (as typed, "" = default), the root
// folder new items go under and what the sample item would become.
func namingRow(k core.MediaKind, pattern, root string) views.NamingRow {
	spec, _ := naming.For(k)
	r := views.NamingRow{Kind: string(k), Label: kindTitle(k), Pattern: naming.Clean(pattern), Default: spec.Default,
		Vars: spec.Vars, FileNamed: spec.FileNamed, Root: root}
	if r.Pattern == spec.Default {
		r.Pattern = ""
	}
	if err := spec.Validate(r.Pattern); err != nil {
		r.Error = err.Error()
	} else {
		r.Preview = spec.Preview(r.Pattern, root)
	}
	return r
}

// namingRows are the rows of every kind with the stored patterns; roots gives the folder
// shown in the preview of each kind.
func (s *Server) namingRows(ctx context.Context, roots map[core.MediaKind]string) []views.NamingRow {
	var out []views.NamingRow
	for _, k := range naming.Kinds {
		out = append(out, namingRow(k, s.App.Setting(ctx, naming.SettingKey(k), ""), roots[k]))
	}
	return out
}

// formNaming reads the patterns of a form (naming_<kind>) and says whether they are all valid.
func formNaming(c *echo.Context, roots map[core.MediaKind]string) ([]views.NamingRow, bool) {
	ok := true
	var out []views.NamingRow
	for _, k := range naming.Kinds {
		r := namingRow(k, c.FormValue("naming_"+string(k)), roots[k])
		ok = ok && r.Error == ""
		out = append(out, r)
	}
	return out, ok
}

// saveNaming stores the patterns of valid rows ("" removes the setting: the default).
func (s *Server) saveNaming(ctx context.Context, rows []views.NamingRow) error {
	for _, r := range rows {
		if err := s.App.SetSetting(ctx, naming.SettingKey(core.MediaKind(r.Kind)), r.Pattern); err != nil {
			return err
		}
	}
	return nil
}

// namingPreview answers the preview of a pattern as it is typed: kind, naming_<kind> and
// path_<kind> (the root folder) from the form.
func (s *Server) namingPreview(c *echo.Context) error {
	k := core.MediaKind(c.QueryParam("kind"))
	if _, ok := naming.For(k); !ok {
		return echo.NewHTTPError(http.StatusNotFound, "unknown kind")
	}
	root := strings.TrimSpace(c.QueryParam("path_" + string(k)))
	return render(c, http.StatusOK, views.NamingPreview(namingRow(k, c.QueryParam("naming_"+string(k)), root)))
}

// setupNamingPreview is the preview of the setup's library step.
func (s *Server) setupNamingPreview(c *echo.Context) error {
	if s.setupStep(c.Request().Context()) != stepLibrary {
		return echo.NewHTTPError(http.StatusNotFound, "not in the setup")
	}
	return s.namingPreview(c)
}

// rootPaths are the first root folder of each kind.
func (s *Server) rootPaths(ctx context.Context) map[core.MediaKind]string {
	out := map[core.MediaKind]string{}
	roots, _ := s.App.RootFolders(ctx, "")
	for _, r := range roots {
		if out[r.Kind] == "" {
			out[r.Kind] = r.Path
		}
	}
	return out
}

// namingSave stores the patterns of Settings → Root folders.
func (s *Server) namingSave(c *echo.Context) error {
	ctx := c.Request().Context()
	rows, ok := formNaming(c, s.rootPaths(ctx))
	if !ok {
		return s.renderRoots(c, http.StatusUnprocessableEntity, rows, "Fix the patterns marked below: nothing was saved.")
	}
	if err := s.saveNaming(ctx, rows); err != nil {
		return err
	}
	s.Log.Info("naming patterns saved", "by", currentUser(c).Username)
	return s.redirect(c, "/settings/roots#naming", "Folder and file names saved: new items follow them. Organize, on an item's page, moves one you already have.")
}
