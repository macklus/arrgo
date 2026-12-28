package web

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/kit/textnorm"
	"github.com/macklus/arrgo/internal/library"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/media/parse"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

// Scanner is what the web needs from the library scanner.
type Scanner interface {
	ScanAll(ctx context.Context) []library.Report
	ScanRoot(ctx context.Context, root store.RootFolder, sub string) (library.Report, error)
	// The same, exploring at most maxItems new or changed items per root folder (0 = all).
	ScanAllLimit(ctx context.Context, maxItems int) []library.Report
	ScanRootLimit(ctx context.Context, root store.RootFolder, sub string, maxItems int) (library.Report, error)
	Last() map[int64]library.Report
	Active() []library.Activity
}

// settingScanMaxItems remembers the last "only the first N items" of a scan, to fill the forms.
const settingScanMaxItems = "scan.max_items"

func (s *Server) libraryToolRoutes(viewer, admin *echo.Group) {
	viewer.GET("/library", s.libraryHome)
	viewer.GET("/library/files", s.libraryFiles)
	admin.POST("/library/scan", s.libraryScan)
	admin.POST("/library/files/:id/assign", s.assignFile)
	admin.GET("/library/import", s.manualImportPage)
	admin.GET("/library/browse-dest", s.destBrowse)
	admin.GET("/library/dest-use", s.destUse)
	admin.POST("/library/import", s.manualImport)
	for kind, seg := range kindPaths {
		k := kind
		admin.GET("/"+seg+"/:id/organize", func(c *echo.Context) error { return s.organizePage(c, k) })
		admin.POST("/"+seg+"/:id/organize", func(c *echo.Context) error { return s.organize(c, k) })
	}
}

func (s *Server) libraryHome(c *echo.Context) error {
	ctx := c.Request().Context()
	roots, _ := s.App.RootFolders(ctx, "")
	var last map[int64]library.Report
	if s.B.Scanner != nil {
		last = s.B.Scanner.Last()
	}
	var h views.LibraryHome
	for _, r := range roots {
		row := views.RootRow{Root: r}
		if rep, ok := last[r.ID]; ok {
			row.LastScan = rep.String()
		}
		h.Roots = append(h.Roots, row)
	}
	h.Unmapped, h.Missing = s.App.CountFilesByStatus(ctx, "unmapped"), s.App.CountFilesByStatus(ctx, "missing")
	h.MaxItems = s.App.Setting(ctx, settingScanMaxItems, "")
	for _, k := range core.Kinds {
		if !s.available(k) {
			continue
		}
		ents, _ := s.App.Entities(ctx, store.EntityFilter{Kind: k, ParentID: -1})
		for _, e := range ents {
			r := s.entityRow(ctx, e)
			switch {
			case r.HasFile && s.upgradable(ctx, e):
				h.Upgradable++
			case !r.HasFile && e.Monitored:
				h.Wanted++
			case r.HasFile:
				h.Have++
			}
		}
	}
	return render(c, http.StatusOK, views.LibraryOverview(s.settingsPage(c, "Library"), h))
}

// upgradable reports whether an entity with a file is below its profile cutoff.
func (s *Server) upgradable(ctx context.Context, e core.Entity) bool {
	if e.Kind == core.KindTV || !e.Monitored {
		return false
	}
	q := s.App.BestQuality(ctx, e.ID)
	if q == "" {
		return false
	}
	pid := e.ProfileID
	if pid == 0 {
		if r, err := s.App.RootFolder(ctx, e.RootID); err == nil {
			pid = r.ProfileID
		}
	}
	p, err := s.App.Profile(ctx, pid)
	return err == nil && p.Upgrades && !p.CutoffMet(q)
}

func (s *Server) libraryFiles(c *echo.Context) error {
	ctx := c.Request().Context()
	status := c.QueryParamOr("status", "unmapped")
	if status != "unmapped" && status != "missing" {
		status = "unmapped"
	}
	files, err := s.App.FilesByStatus(ctx, status, 1000)
	if err != nil {
		return err
	}
	roots := map[int64]store.RootFolder{}
	rs, _ := s.App.RootFolders(ctx, "")
	for _, r := range rs {
		roots[r.ID] = r
	}
	rows := make([]views.FileRow, 0, len(files))
	options := map[core.MediaKind][]views.Option{}
	for _, f := range files {
		r := roots[f.RootID]
		row := views.FileRow{File: f, Path: filepath.Join(r.Path, f.RelPath), Kind: string(r.Kind)}
		if f.EntityID > 0 {
			if e, err := s.App.Entity(ctx, f.EntityID); err == nil {
				row.Entity = views.EntityTitle(e)
			}
		}
		if _, ok := options[r.Kind]; !ok {
			options[r.Kind] = s.entityOptions(ctx, r.Kind)
		}
		row.Options = options[r.Kind]
		rows = append(rows, row)
	}
	return render(c, http.StatusOK, views.LibraryFiles(s.settingsPage(c, strings.ToUpper(status[:1])+status[1:]+" files"), status, rows))
}

// entityOptions lists the entities a file of a kind may be assigned to (episodes for TV).
func (s *Server) entityOptions(ctx context.Context, k core.MediaKind) []views.Option {
	tops, _ := s.App.Entities(ctx, store.EntityFilter{Kind: k, ParentID: -1})
	var out []views.Option
	for _, e := range tops {
		if k != core.KindTV {
			out = append(out, views.Option{Value: fmt.Sprint(e.ID), Label: views.EntityTitle(e)})
			continue
		}
		kids, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: e.ID})
		for _, ch := range kids {
			out = append(out, views.Option{Value: fmt.Sprint(ch.ID), Label: views.ChildTitle(e, ch)})
		}
	}
	return out
}

func (s *Server) assignFile(c *echo.Context) error {
	ctx := c.Request().Context()
	f, err := s.App.File(ctx, paramInt(c, "id"))
	if err != nil {
		return err
	}
	eid := formInt(c, "entity_id")
	e, err := s.App.Entity(ctx, eid)
	if err != nil {
		return s.redirect(c, "/library/files", "Pick an item.")
	}
	if q := strings.TrimSpace(c.FormValue("quality")); q != "" {
		f.Quality = q
	}
	f.EntityID, f.Status = eid, "matched"
	if _, err := s.App.UpsertFile(ctx, f); err != nil {
		return err
	}
	_ = s.App.AddHistory(ctx, eid, "assigned", filepath.Base(f.RelPath), map[string]string{"by": currentUser(c).Username})
	top := e
	if e.ParentID > 0 {
		top, _ = s.App.Entity(ctx, e.ParentID)
	}
	if top.Path == "" {
		top.Path = strings.SplitN(filepath.ToSlash(f.RelPath), "/", 2)[0]
		_, _ = s.App.SaveEntity(ctx, top)
	}
	if j, err := s.App.ActiveJob(ctx, eid); err == nil && j.State == core.StateWanted {
		j.State, j.Error = core.StateImported, "file assigned by hand"
		_ = s.App.SaveJob(ctx, &j)
	}
	return s.redirect(c, "/library/files", filepath.Base(f.RelPath)+" assigned to "+views.EntityTitle(e)+".")
}

func (s *Server) libraryScan(c *echo.Context) error {
	back := "/library"
	if c.FormValue("back") == "/settings/roots" {
		back = "/settings/roots"
	}
	if s.B.Scanner == nil {
		return s.redirect(c, back, "Scanning is not available.")
	}
	ctx := context.WithoutCancel(c.Request().Context())
	limit := max(int(formInt(c, "max_items")), 0)
	_ = s.App.SetSetting(c.Request().Context(), settingScanMaxItems, ifText(limit > 0, strconv.Itoa(limit), ""))
	which := ""
	if limit > 0 {
		which = fmt.Sprintf(" (the first %d new or changed items; the rest at the next scan)", limit)
	}
	if id := formInt(c, "root_id"); id > 0 {
		r, err := s.App.RootFolder(c.Request().Context(), id)
		if err != nil {
			return err
		}
		go s.B.Scanner.ScanRootLimit(ctx, r, "", limit)
		return s.redirect(c, back, "Scanning "+r.Path+which+" in the background: the home page shows its progress, the results are in Settings → Library tools.")
	}
	go s.B.Scanner.ScanAllLimit(ctx, limit)
	return s.redirect(c, back, "Scanning every root folder"+which+" in the background.")
}

// manualImportPage lists the media files under a folder with a guess of their item.
func (s *Server) manualImportPage(c *echo.Context) error {
	ctx := c.Request().Context()
	dir := filepath.Clean(strings.TrimSpace(c.QueryParam("path")))
	p := s.settingsPage(c, "Manual import")
	mi := views.ManualImport{Path: dir}
	if c.QueryParam("path") == "" {
		mi.Path = ""
		return render(c, http.StatusOK, views.ManualImportPage(p, mi))
	}
	if !filepath.IsAbs(dir) {
		mi.Error = "Use an absolute path."
		return render(c, http.StatusOK, views.ManualImportPage(p, mi))
	}
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != dir {
				return filepath.SkipDir
			}
			return nil
		}
		if library.IsMedia(path) {
			files = append(files, path)
		}
		if len(files) >= 500 {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		mi.Error = err.Error()
	}
	sort.Strings(files)
	opts := map[core.MediaKind][]views.Option{}
	for _, f := range files {
		kind, parsed := s.guessFile(f)
		if _, ok := opts[kind]; !ok {
			opts[kind] = s.entityOptions(ctx, kind)
		}
		row := views.ImportRow{Path: f, Kind: string(kind), Quality: parsed.Quality, Options: opts[kind]}
		if info, err := os.Stat(f); err == nil {
			row.Size = info.Size()
		}
		row.Guess = s.guessEntity(ctx, kind, parsed)
		mi.Rows = append(mi.Rows, row)
	}
	return render(c, http.StatusOK, views.ManualImportPage(p, mi))
}

// guessFile parses a loose file with the parser of the kind its extension suggests.
func (s *Server) guessFile(path string) (core.MediaKind, core.Parsed) {
	ext := strings.ToLower(filepath.Ext(path))
	name := filepath.Base(path)
	parent := filepath.Base(filepath.Dir(path))
	try := func(k core.MediaKind) (core.Parsed, bool) {
		h, ok := s.B.Kinds[k]
		if !ok {
			return core.Parsed{}, false
		}
		if p, ok := h.Parse(name); ok {
			return p, true
		}
		return h.Parse(parent)
	}
	switch {
	case media.AudioExt[ext]:
		p, _ := try(core.KindMusic)
		return core.KindMusic, p
	case media.BookExt[ext]:
		p, _ := try(core.KindBook)
		return core.KindBook, p
	}
	if _, ok := s.B.Kinds[core.KindTV]; ok {
		// "Show.S01.1080p/E02.mkv": the folders supply what the file name lacks.
		if p, ok := parse.TVPath(path); ok && p.Title != "" && (p.Episode > 0 || p.AirDate != "" || p.Absolute > 0) {
			return core.KindTV, p
		}
	}
	p, _ := try(core.KindMovie)
	return core.KindMovie, p
}

func (s *Server) guessEntity(ctx context.Context, k core.MediaKind, p core.Parsed) string {
	if p.Title == "" {
		return ""
	}
	ents, _ := s.App.Entities(ctx, store.EntityFilter{Kind: k, ParentID: -1, TitleNorm: []string{textnorm.Title(p.Title)}})
	for _, e := range ents {
		if !media.YearClose(e.Year, p.Year) {
			continue
		}
		if k != core.KindTV {
			return fmt.Sprint(e.ID)
		}
		kids, _ := s.App.Entities(ctx, store.EntityFilter{ParentID: e.ID, Season: p.Season})
		for _, ch := range kids {
			if ch.Episode == p.Episode {
				return fmt.Sprint(ch.ID)
			}
		}
	}
	return ""
}

func (s *Server) manualImport(c *echo.Context) error {
	ctx := c.Request().Context()
	src, eid := c.FormValue("file"), formInt(c, "entity_id")
	back := "/library/import?path=" + filepath.Dir(src)
	if c.FormValue("back") != "" {
		back = "/library/import?path=" + c.FormValue("back")
	}
	if eid == 0 {
		return s.redirect(c, back, "Pick an item for "+filepath.Base(src)+".")
	}
	dst, err := s.B.Engine.ImportFile(ctx, eid, src, strings.TrimSpace(c.FormValue("quality")))
	if err != nil {
		return s.redirect(c, back, "Import failed: "+err.Error())
	}
	return s.redirect(c, back, "Imported as "+dst+".")
}

func (s *Server) organizePage(c *echo.Context, k core.MediaKind) error {
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	plan, err := s.B.Engine.OrganizePlan(c.Request().Context(), e.ID)
	if err != nil {
		return err
	}
	rows := make([][2]string, 0, len(plan))
	for _, r := range plan {
		rows = append(rows, [2]string{r.From, r.To})
	}
	return render(c, http.StatusOK, views.Organize(s.settingsPage(c, "Organize "+views.EntityTitle(e)), entityURL(e), rows))
}

func (s *Server) organize(c *echo.Context, k core.MediaKind) error {
	e, err := s.loadEntity(c, k)
	if err != nil {
		return err
	}
	n, err := s.B.Engine.Organize(c.Request().Context(), e.ID)
	if err != nil {
		return s.redirect(c, entityURL(e), fmt.Sprintf("Renamed %d files, then: %v", n, err))
	}
	return s.redirect(c, entityURL(e), fmt.Sprintf("Renamed %d files.", n))
}
