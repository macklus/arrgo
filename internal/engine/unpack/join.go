package unpack

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

// reRawPart is a video cut in plain byte pieces (Movie.mkv.001, Movie.mkv.002…), not an archive.
var reRawPart = regexp.MustCompile(`(?i)^(.+\.(?:mkv|mp4|m4v|avi|mov|wmv|webm|ts|mpg|mpeg))\.(\d{3})$`)

// IsRawPart reports whether name is one piece of a video cut in byte pieces.
func IsRawPart(name string) bool { return reRawPart.MatchString(filepath.Base(name)) }

// JoinParts joins the pieces of each cut video, in order, into dst. Every piece from .001 on
// must be there: a missing one is an error, not a shorter video.
func JoinParts(dst string, parts []string) ([]string, error) {
	groups := map[string]map[int]string{}
	for _, p := range parts {
		m := reRawPart.FindStringSubmatch(filepath.Base(p))
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		if groups[m[1]] == nil {
			groups[m[1]] = map[int]string{}
		}
		groups[m[1]][n] = p
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return nil, err
	}
	var out []string
	for _, name := range names {
		g := groups[name]
		for i := 1; i <= len(g); i++ {
			if _, ok := g[i]; !ok {
				return nil, fmt.Errorf("%s: piece %03d is missing", name, i)
			}
		}
		target := filepath.Join(dst, filepath.Base(name))
		if err := concat(target, g); err != nil {
			return nil, fmt.Errorf("join %s: %w", name, err)
		}
		out = append(out, target)
	}
	return out, nil
}

func concat(target string, pieces map[int]string) error {
	w, err := os.Create(target)
	if err != nil {
		return err
	}
	for i := 1; i <= len(pieces); i++ {
		r, err := os.Open(pieces[i])
		if err != nil {
			w.Close()
			return err
		}
		_, err = io.Copy(w, r)
		r.Close()
		if err != nil {
			w.Close()
			return err
		}
	}
	if err := w.Sync(); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}
