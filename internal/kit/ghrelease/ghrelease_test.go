package ghrelease_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/kit/ghrelease"
	"github.com/macklus/arrgo/internal/kit/ghrelease/ghreleasetest"
)

func TestParseRepo(t *testing.T) {
	for in, want := range map[string]string{
		"me/catalogs":                          "me/catalogs",
		" https://github.com/me/catalogs/ ":    "me/catalogs",
		"https://github.com/me/catalogs.git":   "me/catalogs",
		"git@github.com:me/arrgo-catalogs.git": "me/arrgo-catalogs",
	} {
		if got, err := ghrelease.ParseRepo(in); err != nil || got != want {
			t.Errorf("ParseRepo(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "catalogs", "me/cat/alogs", "me/cat alogs"} {
		if _, err := ghrelease.ParseRepo(in); err == nil {
			t.Errorf("ParseRepo(%q) accepted", in)
		}
	}
}

func TestReleaseAssets(t *testing.T) {
	gh := ghreleasetest.New(t)
	gh.Expires = "2027-01-01 00:00:00 UTC"
	ctx := context.Background()
	c := &ghrelease.Client{API: gh.URL, Repo: gh.Repo, Token: gh.Token}
	r, err := c.Check(ctx)
	if err != nil || !r.Private || r.Expires.Year() != 2027 {
		t.Fatalf("check: %+v %v", r, err)
	}
	if err := c.CheckWrite(ctx); err != nil || len(gh.Releases) != 0 {
		t.Fatalf("write check: %v (%d releases left)", err, len(gh.Releases))
	}

	rel, err := c.CreateRelease(ctx, "t1", "one", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Upload(ctx, rel, "part.000", strings.NewReader("hello"), 5); err != nil {
		t.Fatal(err)
	}
	if rel, err = c.Publish(ctx, rel); err != nil || rel.Draft {
		t.Fatalf("publish: %v", err)
	}
	rels, err := c.Releases(ctx)
	if err != nil || len(rels) != 1 {
		t.Fatalf("releases %v %v", rels, err)
	}
	// Downloaded through the API, then from the storage without the token.
	client, base := c.FileClient(rels[0])
	resp, err := client.Get(base + "/part.000")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(b) != "hello" {
		t.Fatalf("download: %d %q", resp.StatusCode, b)
	}
	if resp, _ := client.Get(base + "/nope"); resp.StatusCode != 404 {
		t.Fatalf("missing asset: %d", resp.StatusCode)
	}
	if err := c.DeleteRelease(ctx, rels[0]); err != nil || len(gh.Releases) != 0 || gh.Tags["t1"] {
		t.Fatalf("delete: %v", err)
	}

	// Errors say what to fix, never the token.
	bad := &ghrelease.Client{API: gh.URL, Repo: gh.Repo, Token: "github_pat_secret"}
	if _, err := bad.Check(ctx); err == nil || !strings.Contains(err.Error(), "refused the token") || strings.Contains(err.Error(), "github_pat_secret") {
		t.Fatalf("bad token: %v", err)
	}
	gh.ReadOnly = true
	if err := c.CheckWrite(ctx); err == nil || !strings.Contains(err.Error(), "Contents: Read and write") {
		t.Fatalf("read-only token: %v", err)
	}
	gh.ReadOnly, gh.Empty = false, true
	if _, err := c.Check(ctx); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("empty repository: %v", err)
	}
}

// A call GitHub fails on its side is sent again when that is safe (reads, edits, deletions),
// a creation is not; the error names the call.
func TestServerErrors(t *testing.T) {
	old := ghrelease.RetryWait
	ghrelease.RetryWait = time.Millisecond
	defer func() { ghrelease.RetryWait = old }()
	gh := ghreleasetest.New(t)
	ctx := context.Background()
	c := &ghrelease.Client{API: gh.URL, Repo: gh.Repo, Token: gh.Token}
	calls := map[string]int{}
	gh.FailCall = func(method, path string) int {
		calls[method]++
		switch {
		case method == http.MethodGet && calls[method] == 1: // once
			return http.StatusInternalServerError
		case method == http.MethodPost && path == "/releases" && calls[method] == 1:
			return http.StatusBadGateway
		case method == http.MethodDelete: // always
			return http.StatusInternalServerError
		}
		return 0
	}
	if _, err := c.Releases(ctx); err != nil || calls[http.MethodGet] != 2 {
		t.Fatalf("a read failed once: %v after %d tries", err, calls[http.MethodGet])
	}
	_, err := c.CreateRelease(ctx, "t1", "one", "", true)
	if err == nil || calls[http.MethodPost] != 1 || !strings.Contains(err.Error(), "HTTP 502") || !strings.Contains(err.Error(), "(POST /releases)") {
		t.Fatalf("a creation sent again, or the error does not say which call: %v (%d tries)", err, calls[http.MethodPost])
	}
	rel, err := c.CreateRelease(ctx, "t1", "one", "", true)
	if err != nil {
		t.Fatal(err)
	}
	err = c.DeleteRelease(ctx, rel)
	if err == nil || calls[http.MethodDelete] != 3 || !strings.Contains(err.Error(), "(DELETE /releases/") {
		t.Fatalf("a deletion GitHub keeps failing: %v after %d tries", err, calls[http.MethodDelete])
	}
}
