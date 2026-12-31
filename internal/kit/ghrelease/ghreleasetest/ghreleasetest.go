// Package ghreleasetest fakes the part of GitHub's API that ghrelease uses: one repository,
// its releases and their assets, in memory.
package ghreleasetest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Server is a fake GitHub with one repository.
type Server struct {
	*httptest.Server
	Repo     string
	Token    string
	Private  bool
	Empty    bool // no commit yet
	ReadOnly bool // the token cannot write
	Expires  string
	// FailUpload, when it returns true, cuts the upload of that asset.
	FailUpload func(name string) bool
	// FailCall, when it returns a status (not 0), answers that call with it instead
	// (method and the path after the repository, e.g. "DELETE", "/releases/assets/3").
	FailCall func(method, path string) int

	Mu        sync.Mutex
	Releases  []*Release
	Tags      map[string]bool // tags of published releases
	Uploads   int             // assets uploaded
	Downloads int             // assets downloaded
	nextID    int64
	t         testing.TB
}

// Release is a stored release.
type Release struct {
	ID        int64
	Tag, Name string
	Body      string
	Draft     bool
	Created   time.Time
	Published time.Time
	Assets    []*Asset
}

// Asset is a stored asset.
type Asset struct {
	ID   int64
	Name string
	Data []byte
}

// New starts a fake GitHub holding a private, non-empty repository me/catalogs.
func New(t testing.TB) *Server {
	s := &Server{Repo: "me/catalogs", Token: "github_pat_test", Private: true, Tags: map[string]bool{}, t: t}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Published returns the published releases whose tag starts with prefix.
func (s *Server) Published(prefix string) []*Release {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	var out []*Release
	for _, r := range s.Releases {
		if !r.Draft && strings.HasPrefix(r.Tag, prefix) {
			out = append(out, r)
		}
	}
	return out
}

// Drafts counts the draft releases.
func (s *Server) Drafts() int {
	s.Mu.Lock()
	defer s.Mu.Unlock()
	n := 0
	for _, r := range s.Releases {
		if r.Draft {
			n++
		}
	}
	return n
}

func (s *Server) id() int64 { s.nextID++; return s.nextID }

func (s *Server) releaseJSON(r *Release) map[string]any {
	assets := []map[string]any{}
	for _, a := range r.Assets {
		assets = append(assets, map[string]any{"id": a.ID, "name": a.Name, "size": len(a.Data), "state": "uploaded"})
	}
	out := map[string]any{"id": r.ID, "tag_name": r.Tag, "name": r.Name, "body": r.Body, "draft": r.Draft,
		"created_at": r.Created.Format(time.RFC3339), "assets": assets,
		"upload_url": s.URL + "/uploads/repos/" + s.Repo + "/releases/" + strconv.FormatInt(r.ID, 10) + "/assets{?name,label}"}
	if !r.Published.IsZero() {
		out["published_at"] = r.Published.Format(time.RFC3339)
	}
	return out
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"message": msg})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	// Assets are served from storage after a redirect, without the token.
	if id, ok := strings.CutPrefix(r.URL.Path, "/storage/"); ok {
		if r.Header.Get("Authorization") != "" {
			fail(w, http.StatusBadRequest, "the token was sent to the storage")
			return
		}
		s.Mu.Lock()
		defer s.Mu.Unlock()
		for _, rel := range s.Releases {
			for _, a := range rel.Assets {
				if strconv.FormatInt(a.ID, 10) == id {
					w.Write(a.Data)
					return
				}
			}
		}
		http.NotFound(w, r)
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.Token {
		fail(w, http.StatusUnauthorized, "Bad credentials")
		return
	}
	s.Mu.Lock()
	defer s.Mu.Unlock()
	if r.Method != http.MethodGet && s.ReadOnly {
		fail(w, http.StatusForbidden, "Resource not accessible by personal access token")
		return
	}
	p := r.URL.Path
	upload := strings.HasPrefix(p, "/uploads")
	p = strings.TrimPrefix(p, "/uploads")
	rest, ok := strings.CutPrefix(p, "/repos/"+s.Repo)
	if !ok {
		fail(w, http.StatusNotFound, "Not Found")
		return
	}
	if s.FailCall != nil {
		if st := s.FailCall(r.Method, rest); st != 0 {
			fail(w, st, "Server Error")
			return
		}
	}
	switch {
	case rest == "" && r.Method == http.MethodGet:
		if s.Expires != "" {
			w.Header().Set("GitHub-Authentication-Token-Expiration", s.Expires)
		}
		writeJSON(w, http.StatusOK, map[string]any{"full_name": s.Repo, "private": s.Private})
	case rest == "/commits" && r.Method == http.MethodGet:
		if s.Empty {
			fail(w, http.StatusConflict, "Git Repository is empty.")
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{{"sha": "abc"}})
	case rest == "/releases" && r.Method == http.MethodGet:
		rs := append([]*Release{}, s.Releases...)
		sort.Slice(rs, func(i, j int) bool { return rs[i].ID > rs[j].ID })
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		out := []map[string]any{}
		if page <= 1 {
			for _, rel := range rs {
				out = append(out, s.releaseJSON(rel))
			}
		}
		writeJSON(w, http.StatusOK, out)
	case rest == "/releases" && r.Method == http.MethodPost:
		var in struct {
			Tag   string `json:"tag_name"`
			Name  string `json:"name"`
			Body  string `json:"body"`
			Draft bool   `json:"draft"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		for _, rel := range s.Releases {
			if rel.Tag == in.Tag {
				fail(w, http.StatusUnprocessableEntity, "Validation Failed: tag_name already_exists")
				return
			}
		}
		rel := &Release{ID: s.id(), Tag: in.Tag, Name: in.Name, Body: in.Body, Draft: in.Draft, Created: time.Now()}
		if !rel.Draft {
			rel.Published = time.Now()
			s.Tags[rel.Tag] = true
		}
		s.Releases = append(s.Releases, rel)
		writeJSON(w, http.StatusCreated, s.releaseJSON(rel))
	case strings.HasPrefix(rest, "/releases/assets/"):
		id := strings.TrimPrefix(rest, "/releases/assets/")
		for _, rel := range s.Releases {
			for i, a := range rel.Assets {
				if strconv.FormatInt(a.ID, 10) != id {
					continue
				}
				switch r.Method {
				case http.MethodGet:
					if r.Header.Get("Accept") != "application/octet-stream" {
						writeJSON(w, http.StatusOK, map[string]any{"id": a.ID, "name": a.Name})
						return
					}
					s.Downloads++
					http.Redirect(w, r, s.URL+"/storage/"+id, http.StatusFound)
				case http.MethodDelete:
					rel.Assets = append(rel.Assets[:i], rel.Assets[i+1:]...)
					w.WriteHeader(http.StatusNoContent)
				}
				return
			}
		}
		fail(w, http.StatusNotFound, "Not Found")
	case strings.HasPrefix(rest, "/git/refs/tags/") && r.Method == http.MethodDelete:
		tag := strings.TrimPrefix(rest, "/git/refs/tags/")
		if !s.Tags[tag] {
			fail(w, http.StatusUnprocessableEntity, "Reference does not exist")
			return
		}
		delete(s.Tags, tag)
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(rest, "/releases/"):
		idPart, tail, _ := strings.Cut(strings.TrimPrefix(rest, "/releases/"), "/")
		var rel *Release
		idx := -1
		for i, x := range s.Releases {
			if strconv.FormatInt(x.ID, 10) == idPart {
				rel, idx = x, i
			}
		}
		if rel == nil {
			fail(w, http.StatusNotFound, "Not Found")
			return
		}
		switch {
		case upload && tail == "assets" && r.Method == http.MethodPost:
			name := r.URL.Query().Get("name")
			for _, a := range rel.Assets {
				if a.Name == name {
					fail(w, http.StatusUnprocessableEntity, "Validation Failed: already_exists")
					return
				}
			}
			if s.FailUpload != nil && s.FailUpload(name) {
				io.CopyN(io.Discard, r.Body, 10)
				fail(w, http.StatusBadGateway, "upload cut")
				return
			}
			data, err := io.ReadAll(r.Body)
			if err != nil || int64(len(data)) != r.ContentLength {
				fail(w, http.StatusBadRequest, fmt.Sprintf("short body: %v", err))
				return
			}
			a := &Asset{ID: s.id(), Name: name, Data: data}
			rel.Assets = append(rel.Assets, a)
			s.Uploads++
			writeJSON(w, http.StatusCreated, map[string]any{"id": a.ID, "name": a.Name, "size": len(data), "state": "uploaded"})
		case tail == "" && r.Method == http.MethodPatch:
			var in struct {
				Draft *bool `json:"draft"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Draft != nil && !*in.Draft && rel.Draft {
				rel.Draft, rel.Published = false, time.Now()
				s.Tags[rel.Tag] = true
			}
			writeJSON(w, http.StatusOK, s.releaseJSON(rel))
		case tail == "" && r.Method == http.MethodDelete:
			s.Releases = append(s.Releases[:idx], s.Releases[idx+1:]...)
			w.WriteHeader(http.StatusNoContent)
		default:
			fail(w, http.StatusNotFound, "Not Found")
		}
	default:
		fail(w, http.StatusNotFound, "Not Found")
	}
}
