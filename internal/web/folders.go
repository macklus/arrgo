package web

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"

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

// rootBrowse lists the folders inside a root folder for the add forms: an item already
// downloaded is added with its folder, and its files imported. path is relative to the
// root folder; fid names the form's folder field.
func (s *Server) rootBrowse(c *echo.Context) error {
	root, err := s.App.RootFolder(c.Request().Context(), formInt(c, "root_id"))
	if err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "unknown root folder")
	}
	fid := c.QueryParam("fid")
	if fid == "" || strings.ContainsAny(fid, "\"<>' ") {
		return echo.NewHTTPError(http.StatusBadRequest, "bad field")
	}
	rel, ok := insideRoot(root.Path, c.QueryParam("path"))
	if !ok {
		rel = ""
	}
	l := listFolders(filepath.Join(root.Path, rel))
	v := views.RootListing{Root: root.Path, Field: fid, RootID: root.ID}
	if r, ok := insideRoot(root.Path, strings.TrimPrefix(l.Path, root.Path)); ok {
		v.Rel = r
	}
	if v.Rel != "" {
		v.Parent = filepath.Dir(v.Rel)
		if v.Parent == "." {
			v.Parent = ""
		}
	}
	v.Note = l.Note
	for _, d := range l.Dirs {
		v.Dirs = append(v.Dirs, views.FolderEntry{Name: d.Name, Path: filepath.Join(v.Rel, d.Name), Count: d.Count})
	}
	return render(c, http.StatusOK, views.RootFolderBrowser(v))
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
