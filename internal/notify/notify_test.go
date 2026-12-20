package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

type capture struct {
	mu   sync.Mutex
	reqs []*http.Request
	body []string
}

func (c *capture) server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.reqs = append(c.reqs, r)
		c.body = append(c.body, string(b))
		c.mu.Unlock()
		w.WriteHeader(200)
	}))
}

var ev = core.Event{Type: core.EventImport, Title: "Imported Dune (2021)", Message: "Dune (2021) [Bluray-1080p].mkv"}

func TestHTTPNotifiers(t *testing.T) {
	c := &capture{}
	srv := c.server(t)
	defer srv.Close()
	ctx := context.Background()
	notifiers := []core.Notifier{
		&Telegram{Token: "T", ChatID: "42", BaseURL: srv.URL},
		&Discord{Webhook: srv.URL + "/discord"},
		&Ntfy{Server: srv.URL, Topic: "arrgo", Token: "tok"},
		&Gotify{URL: srv.URL, Token: "app"},
		&Webhook{URL: srv.URL + "/hook", Header: "X-Secret: s3"},
	}
	for _, n := range notifiers {
		if err := n.Send(ctx, ev); err != nil {
			t.Fatalf("%T: %v", n, err)
		}
	}
	if c.reqs[0].URL.Path != "/botT/sendMessage" || !strings.Contains(c.body[0], `"chat_id":"42"`) {
		t.Errorf("telegram %s %s", c.reqs[0].URL.Path, c.body[0])
	}
	if !strings.Contains(c.body[1], "**Imported Dune (2021)**") {
		t.Errorf("discord %s", c.body[1])
	}
	if c.reqs[2].URL.Path != "/arrgo" || c.reqs[2].Header.Get("Title") != ev.Title || c.reqs[2].Header.Get("Authorization") != "Bearer tok" {
		t.Errorf("ntfy %s %v", c.reqs[2].URL.Path, c.reqs[2].Header)
	}
	if c.reqs[3].URL.Query().Get("token") != "app" {
		t.Errorf("gotify %s", c.reqs[3].URL)
	}
	var hook map[string]string
	json.Unmarshal([]byte(c.body[4]), &hook)
	if hook["type"] != "import" || c.reqs[4].Header.Get("X-Secret") != "s3" {
		t.Errorf("webhook %v %v", hook, c.reqs[4].Header)
	}
}

// fakeSMTP accepts one message and returns it.
func fakeSMTP(t *testing.T) (addr string, got chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got = make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		defer ln.Close()
		r := bufio.NewReader(conn)
		w := func(s string) { conn.Write([]byte(s + "\r\n")) }
		w("220 fake")
		var data strings.Builder
		inData := false
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					w("250 ok")
					got <- data.String()
					continue
				}
				data.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				w("250 fake")
			case cmd == "DATA":
				inData = true
				w("354 go")
			case cmd == "QUIT":
				w("221 bye")
				return
			default:
				w("250 ok")
			}
		}
	}()
	return ln.Addr().String(), got
}

func TestEmail(t *testing.T) {
	addr, got := fakeSMTP(t)
	host, port, _ := net.SplitHostPort(addr)
	m := &Email{Host: host, Port: port, From: "arrgo@example.com", To: []string{"me@example.com"}}
	if err := m.Send(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-got:
		if !strings.Contains(msg, "Subject: [arrgo] Imported Dune (2021)") {
			t.Fatalf("message %q", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no mail")
	}
}

func TestScript(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	script := filepath.Join(dir, "hook.sh")
	os.WriteFile(script, []byte("#!/bin/sh\necho \"$ARRGO_EVENT_TYPE|$ARRGO_EVENT_TITLE\" > "+out+"\n"), 0o755)
	if err := (&Script{Path: script}).Send(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); strings.TrimSpace(string(b)) != "import|Imported Dune (2021)" {
		t.Fatalf("script wrote %q", b)
	}
}

func TestDispatcherFiltersEvents(t *testing.T) {
	c := &capture{}
	srv := c.server(t)
	defer srv.Close()
	ctx := context.Background()
	db, _ := store.OpenMigrated(ctx, filepath.Join(t.TempDir(), "app.db"), "app")
	defer db.Close()
	a := store.App{DB: db}
	a.SaveComponent(ctx, store.TableNotifiers, store.Component{Name: "hook", Type: "webhook", Enabled: true,
		Config: map[string]string{"url": srv.URL}, Events: []string{"failure"}})
	d := &Dispatcher{App: a, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	d.Announce(ctx, ev) // import: not subscribed
	d.Announce(ctx, core.Event{Type: core.EventFailure, Title: "failed"})
	time.Sleep(200 * time.Millisecond)
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.body) != 1 || !strings.Contains(c.body[0], `"type":"failure"`) {
		t.Fatalf("sent %v", c.body)
	}
	if _, err := Build(store.Component{Type: "telegram", Config: map[string]string{}}, ""); err == nil {
		t.Fatal("missing token must fail")
	}
}

func TestScriptConfinedToDir(t *testing.T) {
	dir := t.TempDir()
	scripts := filepath.Join(dir, "scripts")
	os.MkdirAll(scripts, 0o755)
	os.WriteFile(filepath.Join(scripts, "ok.sh"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(dir, "outside.sh"), []byte("#!/bin/sh\n"), 0o755)
	comp := func(p string) store.Component {
		return store.Component{Type: "script", Config: map[string]string{"path": p}}
	}
	if _, err := Build(comp("ok.sh"), scripts); err != nil {
		t.Fatalf("script inside the folder refused: %v", err)
	}
	for _, p := range []string{filepath.Join(dir, "outside.sh"), "../outside.sh", "/bin/sh"} {
		if _, err := Build(comp(p), scripts); err == nil {
			t.Errorf("%s accepted", p)
		}
	}
}

func TestOneLine(t *testing.T) {
	if got := oneLine("x\r\nBcc: a@b"); got != "x  Bcc: a@b" {
		t.Fatalf("oneLine = %q", got)
	}
}
