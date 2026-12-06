package usenet

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/download"
)

const nzb = `<?xml version="1.0"?><nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"><file subject="x"/></nzb>`

func indexer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, nzb) }))
}

func TestSABnzbd(t *testing.T) {
	idx := indexer()
	defer idx.Close()
	done := false
	sab := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("apikey") != "k" {
			io.WriteString(w, `{"error":"API Key Incorrect"}`)
			return
		}
		switch r.URL.Query().Get("mode") {
		case "version":
			io.WriteString(w, `{"version":"4.4"}`)
		case "addfile":
			r.ParseMultipartForm(1 << 20)
			f, _, _ := r.FormFile("name")
			b, _ := io.ReadAll(f)
			if !strings.Contains(string(b), "<nzb") || r.URL.Query().Get("cat") != "arrgo" {
				t.Errorf("upload %q cat %q", b, r.URL.Query().Get("cat"))
			}
			io.WriteString(w, `{"status":true,"nzo_ids":["SABnzbd_nzo_1"]}`)
		case "queue":
			if done {
				io.WriteString(w, `{"queue":{"slots":[]}}`)
			} else {
				io.WriteString(w, `{"queue":{"slots":[{"nzo_id":"SABnzbd_nzo_1","percentage":"42","status":"Downloading"}]}}`)
			}
		case "history":
			io.WriteString(w, `{"history":{"slots":[{"nzo_id":"SABnzbd_nzo_1","status":"Completed","storage":"/downloads/complete/X"}]}}`)
		}
	}))
	defer sab.Close()
	s := &SABnzbd{URL: sab.URL, APIKey: "k", Category: "arrgo", PathMaps: []download.PathMap{{Remote: "/downloads", Local: "/data/downloads/usenet"}}}
	ctx := context.Background()
	if err := s.Test(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.Handles("nzb+http://x") || s.Handles("magnet:?x") {
		t.Fatal("Handles")
	}
	id, err := s.Add(ctx, core.Release{Item: core.Item{Title: "X", Ref: core.SourceRef("nzb+" + idx.URL + "/get")}})
	if err != nil || id != "SABnzbd_nzo_1" {
		t.Fatalf("add %s %v", id, err)
	}
	if p, _ := s.Status(ctx, id); p.Percent != 42 || p.Done {
		t.Fatalf("queue %+v", p)
	}
	done = true
	if p, _ := s.Status(ctx, id); !p.Done || p.Path != "/data/downloads/usenet/complete/X" {
		t.Fatalf("history %+v", p)
	}
	if err := (&SABnzbd{URL: sab.URL, APIKey: "bad"}).Test(ctx); err == nil {
		t.Fatal("bad key")
	}
}

func TestNZBGet(t *testing.T) {
	idx := indexer()
	defer idx.Close()
	ng := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "nzbget" || p != "tegbzn6789" {
			w.WriteHeader(401)
			return
		}
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "version":
			io.WriteString(w, `{"result":"24.0"}`)
		case "append":
			b, _ := base64.StdEncoding.DecodeString(req.Params[1].(string))
			if !strings.Contains(string(b), "<nzb") {
				t.Errorf("content %q", b)
			}
			io.WriteString(w, `{"result":17}`)
		case "listgroups":
			io.WriteString(w, `{"result":[]}`)
		case "history":
			io.WriteString(w, `{"result":[{"NZBID":17,"Status":"SUCCESS/ALL","DestDir":"/data/downloads/usenet/X"}]}`)
		case "editqueue":
			io.WriteString(w, `{"result":true}`)
		}
	}))
	defer ng.Close()
	n := &NZBGet{URL: ng.URL, User: "nzbget", Password: "tegbzn6789"}
	ctx := context.Background()
	if err := n.Test(ctx); err != nil {
		t.Fatal(err)
	}
	id, err := n.Add(ctx, core.Release{Item: core.Item{Title: "X", Ref: core.SourceRef("nzb+" + idx.URL)}})
	if err != nil || id != "17" {
		t.Fatalf("add %s %v", id, err)
	}
	if p, _ := n.Status(ctx, id); !p.Done || p.Path != "/data/downloads/usenet/X" {
		t.Fatalf("status %+v", p)
	}
	if err := n.Remove(ctx, id, true); err != nil {
		t.Fatal(err)
	}
}
