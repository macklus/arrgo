package library

import (
	"context"
	"net/url"
	"strconv"
	"strings"

	"github.com/macklus/arrgo/internal/core"
)

// InternetArchive searches the texts of archive.org and offers their freely downloadable
// files (lending-only books are left out).
var InternetArchive = Connector{Name: "internetarchive", Label: "Internet Archive", URL: "https://archive.org",
	Search: func(ctx context.Context, c Client, q core.Query) ([]core.Item, error) {
		// The query is "author title" (book handler): matched against every field.
		query := "mediatype:texts AND (" + q.Text + ")"
		var res struct {
			Response struct {
				Docs []struct {
					Identifier string `json:"identifier"`
					Title      string `json:"title"`
					Creator    any    `json:"creator"`
					Year       any    `json:"year"`
				} `json:"docs"`
			} `json:"response"`
		}
		v := url.Values{"q": {query}, "fl[]": {"identifier", "title", "creator", "year"}, "rows": {"10"}, "output": {"json"}}
		if err := c.JSON(ctx, "/advancedsearch.php?"+v.Encode(), &res); err != nil {
			return nil, err
		}
		var out []core.Item
		for _, d := range res.Response.Docs {
			var meta struct {
				Metadata map[string]any `json:"metadata"`
				Files    []struct {
					Name   string `json:"name"`
					Format string `json:"format"`
					Size   string `json:"size"`
				} `json:"files"`
			}
			if err := c.JSON(ctx, "/metadata/"+url.PathEscape(d.Identifier), &meta); err != nil {
				return out, err
			}
			if str(meta.Metadata["access-restricted-item"]) == "true" {
				continue // lending library: no free download
			}
			best, bestRank := -1, -1
			for i, f := range meta.Files {
				r := c.rank(archiveFormat(f.Format, f.Name))
				if r >= 0 && (bestRank < 0 || r < bestRank) {
					best, bestRank = i, r
				}
			}
			if best < 0 {
				continue
			}
			f := meta.Files[best]
			size, _ := strconv.ParseInt(f.Size, 10, 64)
			year, _ := strconv.Atoi(firstN(str(d.Year), 4))
			out = append(out, c.Item("ia:"+d.Identifier+"/"+f.Name, str(d.Creator), d.Title, year, archiveFormat(f.Format, f.Name),
				c.Base+"/download/"+url.PathEscape(d.Identifier)+"/"+url.PathEscape(f.Name), size))
		}
		return out, nil
	}}

func archiveFormat(format, name string) string {
	switch l := strings.ToLower(format); {
	case l == "epub":
		return "epub"
	case strings.Contains(l, "pdf"):
		return "pdf"
	case strings.Contains(l, "mobi") || strings.HasSuffix(strings.ToLower(name), ".mobi"):
		return "mobi"
	}
	return ""
}

// Gutenberg searches Project Gutenberg's public domain books through the Gutendex API.
var Gutenberg = Connector{Name: "gutenberg", Label: "Project Gutenberg", URL: "https://gutendex.com",
	Search: func(ctx context.Context, c Client, q core.Query) ([]core.Item, error) {
		text := q.Text
		var res struct {
			Results []struct {
				ID      int `json:"id"`
				Title   string
				Authors []struct {
					Name string `json:"name"`
				} `json:"authors"`
				Formats map[string]string `json:"formats"`
			} `json:"results"`
		}
		if err := c.JSON(ctx, "/books?search="+url.QueryEscape(text), &res); err != nil {
			return nil, err
		}
		mimes := map[string]string{"epub": "application/epub+zip", "mobi": "application/x-mobipocket-ebook", "pdf": "application/pdf"}
		var out []core.Item
		for _, b := range res.Results {
			author := ""
			if len(b.Authors) > 0 {
				author = gutenbergName(b.Authors[0].Name)
			}
			for _, f := range c.Formats {
				if u := b.Formats[mimes[strings.ToLower(f)]]; u != "" {
					out = append(out, c.Item("gutenberg:"+strconv.Itoa(b.ID)+":"+f, author, b.Title, 0, strings.ToLower(f), u, 0))
					break
				}
			}
		}
		return out, nil
	}}

// gutenbergName turns "Austen, Jane" into "Jane Austen".
func gutenbergName(n string) string {
	if last, first, ok := strings.Cut(n, ", "); ok {
		return strings.TrimSpace(first) + " " + strings.TrimSpace(last)
	}
	return n
}

// str reads a JSON value that may be a string or a list of strings.
func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		if len(t) > 0 {
			return str(t[0])
		}
	case float64:
		return strconv.Itoa(int(t))
	}
	return ""
}

func firstN(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
