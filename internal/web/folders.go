package web

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/media"
	"github.com/macklus/arrgo/internal/store"
	"github.com/macklus/arrgo/internal/web/views"
)

const (
	browseDefault  = "/data" // where the browser opens when the input is empty
	browseMaxDirs  = 500     // folders listed at most
	browseMaxCount = 300     // folders counted at most (one directory read each)
)

// setupBrowse renders the folder browser of a setup library row. With pick=1 the folder also
// goes into the row's input.
func (s *Server) setupBrowse(c *echo.Context) error {
	if ok, err := s.setupAdmin(c, stepLibrary); !ok {
		return err
	}
	kind := c.QueryParam("kind")
	i := -1
	for j, k := range setupKinds {
		if string(k.Kind) == kind {
			i = j
		}
	}
	if i < 0 {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown kind")
	}
	path := c.QueryParam("path")
	if path == "" {
		path = c.QueryParam("path_" + kind)
	}
	l := listFolders(path)
	var picked *views.SetupFolder
	if c.QueryParam("pick") != "" {
		k := setupKinds[i]
		picked = &views.SetupFolder{Kind: kind, Label: k.Label, Hint: k.Hint, Path: l.Path}
	}
	return render(c, http.StatusOK, views.SetupFolderBrowser(kind, l, picked))
}

// listFolders lists the subfolders of path. A path that does not exist opens its nearest
// existing parent; an empty or relative one opens /data (or / without it). Hidden folders and
// Synology's @eaDir-style folders are left out.
func listFolders(path string) views.FolderListing {
	path = strings.TrimSpace(path)
	if path == "" || !filepath.IsAbs(path) {
		path = browseDefault
	}
	path = filepath.Clean(path)
	asked, note := path, ""
	for !isDir(path) && path != "/" {
		path = filepath.Dir(path)
	}
	if path != asked {
		note = asked + " does not exist; showing " + path + "."
	}
	l := views.FolderListing{Path: path, Note: note}
	if path != "/" {
		l.Parent = filepath.Dir(path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		l.Note = "Cannot read " + path + ": " + errText(err)
		return l
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") {
			continue
		}
		full := filepath.Join(path, name)
		if !e.IsDir() && (e.Type()&os.ModeSymlink == 0 || !isDir(full)) {
			continue
		}
		l.Dirs = append(l.Dirs, views.FolderEntry{Name: name, Path: full, Count: -1})
	}
	slices.SortFunc(l.Dirs, func(a, b views.FolderEntry) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	if len(l.Dirs) > browseMaxDirs {
		l.Note = "Showing the first " + strconv.Itoa(browseMaxDirs) + " of " + strconv.Itoa(len(l.Dirs)) + " folders; type the path to go deeper."
		l.Dirs = l.Dirs[:browseMaxDirs]
	}
	if len(l.Dirs) <= browseMaxCount {
		for i := range l.Dirs {
			if es, err := os.ReadDir(l.Dirs[i].Path); err == nil {
				n := 0
				for _, e := range es {
					if !strings.HasPrefix(e.Name(), ".") && !strings.HasPrefix(e.Name(), "@") {
						n++
					}
				}
				l.Dirs[i].Count = n
			}
		}
	}
	return l
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// errText is the reason of a file system error without the path, which the page already shows.
func errText(err error) string {
	if pe, ok := err.(*os.PathError); ok {
		return pe.Err.Error()
	}
	return err.Error()
}

// destBrowse is the destination browser of the add forms: the root folders of the kind
// (when there are several), then the folders inside one. "Use" (destUse) makes a folder the
// item's destination. fid names the form; named is where arrgo would put it by itself.
func (s *Server) destBrowse(c *echo.Context) error {
	ctx := c.Request().Context()
	k := core.MediaKind(c.QueryParam("kind"))
	fid := c.QueryParam("fid")
	if !k.Valid() || !validFID(fid) {
		return echo.NewHTTPError(http.StatusBadRequest, "bad destination")
	}
	roots, _ := s.App.RootFolders(ctx, k)
	v := views.DestListing{Kind: string(k), Field: fid, Named: c.QueryParam("named"), Several: len(roots) > 1}
	var root *store.RootFolder
	if id := queryInt(c, "root_id", 0); id > 0 {
		for i := range roots {
			if roots[i].ID == id {
				root = &roots[i]
			}
		}
	}
	if root == nil && len(roots) == 1 {
		root = &roots[0]
	}
	if root == nil || c.QueryParam("roots") == "1" && len(roots) > 1 {
		for _, r := range roots {
			v.Roots = append(v.Roots, views.FolderEntry{Name: r.Path, Path: strconv.FormatInt(r.ID, 10), Count: -1})
		}
		return render(c, http.StatusOK, views.DestFolderBrowser(v))
	}
	rel, ok := insideRoot(root.Path, c.QueryParam("path"))
	if !ok {
		rel = ""
	}
	l := listFolders(filepath.Join(root.Path, rel))
	v.Root, v.RootID, v.Note = root.Path, root.ID, l.Note
	if r, ok := insideRoot(root.Path, strings.TrimPrefix(l.Path, root.Path)); ok {
		v.Rel = r
	}
	if v.Rel != "" {
		if v.Parent = filepath.Dir(v.Rel); v.Parent == "." {
			v.Parent = ""
		}
	}
	for _, d := range l.Dirs {
		v.Dirs = append(v.Dirs, views.FolderEntry{Name: d.Name, Path: filepath.Join(v.Rel, d.Name), Count: d.Count})
	}
	return render(c, http.StatusOK, views.DestFolderBrowser(v))
}

// destUse makes a folder (inside a root folder of the kind) the destination of an add form,
// or (path empty) goes back to the folder arrgo names. An existing folder is read: what it
// holds is shown, and on the form added by hand its title, year and ids fill the fields left
// empty.
func (s *Server) destUse(c *echo.Context) error {
	ctx := c.Request().Context()
	k := core.MediaKind(c.QueryParam("kind"))
	fid := c.QueryParam("fid")
	if !k.Valid() || !validFID(fid) {
		return echo.NewHTTPError(http.StatusBadRequest, "bad destination")
	}
	root, err := s.App.RootFolder(ctx, queryInt(c, "root_id", 0))
	if err != nil || root.Kind != k {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown root folder")
	}
	rel, ok := insideRoot(root.Path, c.QueryParam("path"))
	if !ok {
		return echo.NewHTTPError(http.StatusBadRequest, "outside the root folder")
	}
	d := views.DestChoice{Field: fid, RootID: root.ID, Root: root.Path, Rel: rel, Named: c.QueryParam("named"), Hand: fid == "hand"}
	if rel != "" {
		d.Info = s.readFolder(k, filepath.Join(root.Path, rel))
		// The hand form: fill only what was left empty.
		for _, f := range []struct {
			name string
			set  *string
		}{{"title", &d.Title}, {"year", &d.Year}, {"tmdb", &d.TMDB}, {"imdb", &d.IMDb}} {
			if strings.TrimSpace(c.QueryParam(f.name)) != "" {
				continue
			}
			switch f.name {
			case "title":
				*f.set = d.Info.Title
			case "year":
				if d.Info.Year > 0 {
					*f.set = strconv.Itoa(d.Info.Year)
				}
			case "tmdb":
				*f.set = d.Info.TMDB
			case "imdb":
				*f.set = d.Info.IMDb
			}
		}
	}
	return render(c, http.StatusOK, views.DestChosen(d))
}

// validFID is the id of an add form's destination ("hand", "0", "1"…).
func validFID(fid string) bool {
	if fid == "" || len(fid) > 20 {
		return false
	}
	for _, r := range fid {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

var (
	reNFOIMDb = regexp.MustCompile(`\btt\d{6,9}\b`)
	reNFOTMDB = regexp.MustCompile(`(?i)<tmdbid>\s*(\d+)\s*</tmdbid>|themoviedb\.org/(?:movie|tv)/(\d+)|<uniqueid[^>]*type="tmdb"[^>]*>\s*(\d+)`)
)

// readFolder says what an existing folder holds for an item of kind k: its media files (the
// largest first), what their names and the folder say (title, year, quality) and the ids of
// its tags and .nfo files. Three levels deep at most.
func (s *Server) readFolder(k core.MediaKind, dir string) views.FolderInfo {
	var info views.FolderInfo
	h, err := s.B.Kinds.Get(k)
	if err != nil {
		return info
	}
	type file struct {
		rel  string
		size int64
	}
	var files []file
	base := filepath.Base(dir)
	_ = filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, path)
		if e.IsDir() {
			if strings.Count(rel, string(filepath.Separator)) >= 3 || strings.HasPrefix(e.Name(), ".") && path != dir {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := e.Info()
		if err != nil {
			return nil
		}
		if strings.EqualFold(filepath.Ext(e.Name()), ".nfo") && fi.Size() < 1<<20 {
			if b, err := os.ReadFile(path); err == nil {
				if m := reNFOIMDb.Find(b); m != nil && info.IMDb == "" {
					info.IMDb = string(m)
				}
				if m := reNFOTMDB.FindSubmatch(b); m != nil && info.TMDB == "" {
					for _, g := range m[1:] {
						if len(g) > 0 {
							info.TMDB = string(g)
						}
					}
				}
			}
			return nil
		}
		if h.MediaFile(e.Name(), fi.Size()) {
			files = append(files, file{rel, fi.Size()})
			info.Size += fi.Size()
		}
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].size > files[j].size })
	info.Files = len(files)
	for i, f := range files {
		if i < 3 {
			info.Names = append(info.Names, f.rel)
		}
	}
	// What the names say: the folder's tag, then the largest file read within its folder.
	if prov, id, ok := media.ParseIDTag(base); ok {
		switch prov {
		case "tmdb":
			info.TMDB = id
		case "imdb":
			info.IMDb = id
		}
	}
	if pp, ok := h.(core.PathParser); ok {
		rel := base
		if len(files) > 0 {
			rel = filepath.Join(base, files[0].rel)
		}
		if p, ok := pp.ParsePath(rel); ok {
			info.Title, info.Year, info.Quality = p.Title, p.Year, p.Quality
		}
	}
	return info
}

// insideRoot cleans a path relative to a root folder ("" = the root folder itself); ok is
// false when it would leave the root folder.
func insideRoot(root, rel string) (string, bool) {
	rel = strings.Trim(strings.TrimSpace(rel), "/")
	if rel == "" {
		return "", true
	}
	clean := filepath.Clean(rel)
	if clean == "." {
		return "", true
	}
	if clean == ".." || strings.HasPrefix(clean, "../") || filepath.IsAbs(clean) {
		return "", false
	}
	full := filepath.Join(root, clean)
	if !strings.HasPrefix(full, filepath.Clean(root)+string(filepath.Separator)) {
		return "", false
	}
	return clean, true
}
