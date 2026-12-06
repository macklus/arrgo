package web

import (
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/labstack/echo/v5"
)

const sessFlash = "flash"

// flash stores a message shown on the next page.
func (s *Server) flash(c *echo.Context, msg string) {
	s.Sessions.Put(c.Request().Context(), sessFlash, msg)
}

// redirect stores a flash message and redirects with 303.
func (s *Server) redirect(c *echo.Context, to, msg string) error {
	if msg != "" {
		s.flash(c, msg)
	}
	return c.Redirect(http.StatusSeeOther, to)
}

func formInt(c *echo.Context, name string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(c.FormValue(name)), 10, 64)
	return n
}

func paramInt(c *echo.Context, name string) int64 {
	n, _ := strconv.ParseInt(c.Param(name), 10, 64)
	return n
}

func queryInt(c *echo.Context, name string, def int64) int64 {
	n, err := strconv.ParseInt(c.QueryParam(name), 10, 64)
	if err != nil {
		return def
	}
	return n
}

func formBool(c *echo.Context, name string) bool {
	v := c.FormValue(name)
	return v == "on" || v == "true" || v == "1" || v == "yes"
}

// splitList splits a comma or newline separated list, trimming blanks.
func splitList(s string) []string {
	f := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' })
	out := f[:0]
	for _, v := range f {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// isHTMX reports whether the request comes from htmx.
func isHTMX(c *echo.Context) bool { return c.Request().Header.Get("HX-Request") == "true" }

func parseFloat(s string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// sendFile streams a file from an absolute path as a download.
func sendFile(c *echo.Context, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return echo.ErrNotFound
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.IsDir() {
		return echo.ErrNotFound
	}
	c.Response().Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	c.Response().Header().Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
	return c.Stream(http.StatusOK, "application/octet-stream", f)
}
