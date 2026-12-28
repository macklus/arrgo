package views

import (
	"net/url"
	"strconv"

	"github.com/a-h/templ"
)

// FolderListing is one directory shown by the folder browser.
type FolderListing struct {
	Path   string // the directory listed
	Parent string // "" at the top
	Dirs   []FolderEntry
	Note   string // why the list is incomplete or why another directory is shown
}

// FolderEntry is a subdirectory in a listing.
type FolderEntry struct {
	Name, Path string
	Count      int // entries inside; -1 when not counted
}

// browseURL opens path in the browser of a setup folder row and puts it in the row's input.
func browseURL(kind, path string) string {
	return "/setup/browse?" + url.Values{"kind": {kind}, "path": {path}, "pick": {"1"}}.Encode()
}

func countText(n int) string {
	switch {
	case n < 0:
		return ""
	case n == 1:
		return "1 item"
	}
	return strconv.Itoa(n) + " items"
}

// oobAttrs marks an element to be swapped out of band by htmx.
func oobAttrs(oob bool) templ.Attributes {
	if oob {
		return templ.Attributes{"hx-swap-oob": "true"}
	}
	return templ.Attributes{}
}

// RootListing is the folders inside a root folder, for the add forms (paths relative to it).
type RootListing struct {
	Root   string // the root folder
	RootID int64
	Rel    string // the folder listed, inside the root ("" = the root itself)
	Parent string // its parent, inside the root
	Dirs   []FolderEntry
	Note   string
	Field  string // the id of the form's folder field the choice goes to
}

// browseRootURL lists a folder inside the root folder of l.
func (l RootListing) browseRootURL(rel string) string {
	return "/library/browse-root?root_id=" + strconv.FormatInt(l.RootID, 10) + "&fid=" + url.QueryEscape(l.Field) + "&path=" + url.QueryEscape(rel)
}
