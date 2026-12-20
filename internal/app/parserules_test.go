package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/macklus/arrgo/internal/kit/auth"
	"github.com/macklus/arrgo/internal/media/parse"
)

// Parse rules live in the database: builtin ones are synced, admins add their own on
// the web, and every change raises the parse version so the index is parsed again.
func TestParseRulesInDatabase(t *testing.T) {
	defer func() {
		rs, _ := parse.Compile(parse.Builtin())
		parse.Use(rs, 0)
	}()
	cfg := testConfig(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := New(ctx, cfg, quiet, "test")
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := a.Repo.ParseRules(ctx)
	if len(rules) != len(parse.Builtin()) {
		t.Fatalf("synced %d builtin rules", len(rules))
	}
	v1 := parse.CurrentVersion()
	h, _ := auth.HashPassword("admin password")
	a.Repo.CreateUser(ctx, "admin", h, "admin")
	srv := httptest.NewServer(a.Web)
	defer srv.Close()
	w := login(t, srv.URL, "admin", "admin password")

	if p := w.page("/settings/parsing?test=" + url.QueryEscape("Serie [HDTV 720p][Cap.101_103][Castellano]")); !strings.Contains(p, "cap-code") || !strings.Contains(p, "1, 2, 3") {
		t.Fatalf("test box: %s", p)
	}
	// An invalid rule is refused with the reason.
	code, _, body := w.post("/settings/parsing", url.Values{"kind": {"tv"}, "name": {"bad"}, "pattern": {`(?P<colour>\d)`}, "priority": {"5"}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "colour") {
		t.Fatalf("bad rule: %d %s", code, body)
	}
	// A rule whose example does not parse is refused too.
	code, _, _ = w.post("/settings/parsing", url.Values{"kind": {"tv"}, "name": {"chap"}, "pattern": {`\bChap (?P<season>\d+) (?P<episode>\d+)\b`},
		"priority": {"5"}, "example": {"nothing to see"}, "enabled": {"on"}})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("example not checked: %d", code)
	}
	code, loc, _ := w.post("/settings/parsing", url.Values{"kind": {"tv"}, "name": {"chap"}, "pattern": {`\bChap (?P<season>\d+) (?P<episode>\d+)\b`},
		"priority": {"5"}, "example": {"My Show Chap.2.14"}, "enabled": {"on"}})
	if code != http.StatusSeeOther || loc != "/settings/parsing" {
		t.Fatalf("save: %d %s", code, loc)
	}
	if p, ok := parse.TV("My.Show.Chap.2.14.720p.mkv"); !ok || p.Season != 2 || !slices.Equal(p.Episodes, []int{14}) {
		t.Fatalf("the new rule is not active: %+v", p)
	}
	v2 := parse.CurrentVersion()
	if v2 <= v1 {
		t.Fatalf("version %d → %d", v1, v2)
	}
	// Builtin rules can be disabled, not edited or deleted.
	rules, _ = a.Repo.ParseRules(ctx)
	var cap int64
	for _, r := range rules {
		if r.Name == "cap-code" {
			cap = r.ID
		}
	}
	w.post("/settings/parsing/"+itoa(cap)+"/delete", url.Values{})
	if code, _, _ := w.post("/settings/parsing/"+itoa(cap), url.Values{"kind": {"tv"}, "name": {"x"}, "pattern": {`S(?P<season>\d+)`}}); code != http.StatusBadRequest {
		t.Fatalf("builtin edit: %d", code)
	}
	w.post("/settings/parsing/"+itoa(cap)+"/toggle", url.Values{})
	if e := parse.Explain("Serie [HDTV][Cap.205][Castellano]"); e.TVRule == "cap-code" {
		t.Fatal("cap-code still active")
	}
	a.Close()

	// A restart keeps the admin's choices and the parse version.
	b, err := New(ctx, cfg, quiet, "test")
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := b.Repo.ParseRule(ctx, cap); r.Name != "cap-code" || r.Enabled {
		t.Fatalf("after restart: %+v", r)
	}
	if parse.CurrentVersion() <= v2 {
		t.Fatalf("version went back: %d", parse.CurrentVersion())
	}
	v3 := parse.CurrentVersion()
	b.Close()
	c, _ := New(ctx, cfg, quiet, "test")
	c.Close()
	if parse.CurrentVersion() != v3 {
		t.Fatal("a restart without changes must keep the version")
	}
}
