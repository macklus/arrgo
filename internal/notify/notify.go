// Package notify sends events (grab, import, upgrade, failure, health, request) to the
// configured notifiers: Telegram bot, Discord, ntfy, Gotify, email, webhook and script.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/macklus/arrgo/internal/kit/fetch"

	"github.com/macklus/arrgo/internal/core"
	"github.com/macklus/arrgo/internal/store"
)

func post(ctx context.Context, hc *http.Client, u, contentType string, body []byte, headers map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := hc.Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func text(e core.Event) string {
	if e.Message == "" {
		return e.Title
	}
	return e.Title + "\n" + e.Message
}

// Telegram sends messages through a bot (Bot API sendMessage).
type Telegram struct {
	Label   string
	Token   string
	ChatID  string
	BaseURL string // default https://api.telegram.org
	HTTP    *http.Client
}

func (t *Telegram) Name() string { return t.Label }

func (t *Telegram) Send(ctx context.Context, e core.Event) error {
	base := t.BaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	body, _ := json.Marshal(map[string]any{"chat_id": t.ChatID, "text": text(e), "disable_web_page_preview": true})
	return post(ctx, t.HTTP, strings.TrimRight(base, "/")+"/bot"+t.Token+"/sendMessage", "application/json", body, nil)
}

// Discord posts to a channel webhook.
type Discord struct {
	Label   string
	Webhook string
	HTTP    *http.Client
}

func (d *Discord) Name() string { return d.Label }

func (d *Discord) Send(ctx context.Context, e core.Event) error {
	body, _ := json.Marshal(map[string]any{"username": "arrgo", "content": "**" + e.Title + "**\n" + e.Message})
	return post(ctx, d.HTTP, d.Webhook, "application/json", body, nil)
}

// Ntfy publishes to an ntfy topic.
type Ntfy struct {
	Label  string
	Server string // https://ntfy.sh
	Topic  string
	Token  string
	HTTP   *http.Client
}

func (n *Ntfy) Name() string { return n.Label }

func (n *Ntfy) Send(ctx context.Context, e core.Event) error {
	server := n.Server
	if server == "" {
		server = "https://ntfy.sh"
	}
	h := map[string]string{"Title": e.Title, "Tags": e.Type}
	if n.Token != "" {
		h["Authorization"] = "Bearer " + n.Token
	}
	if e.Type == core.EventFailure || e.Type == core.EventHealth {
		h["Priority"] = "high"
	}
	return post(ctx, n.HTTP, strings.TrimRight(server, "/")+"/"+url.PathEscape(n.Topic), "text/plain", []byte(orTitle(e)), h)
}

func orTitle(e core.Event) string {
	if e.Message != "" {
		return e.Message
	}
	return e.Title
}

// Gotify posts to a Gotify server with an application token.
type Gotify struct {
	Label string
	URL   string
	Token string
	HTTP  *http.Client
}

func (g *Gotify) Name() string { return g.Label }

func (g *Gotify) Send(ctx context.Context, e core.Event) error {
	prio := 5
	if e.Type == core.EventFailure || e.Type == core.EventHealth {
		prio = 8
	}
	body, _ := json.Marshal(map[string]any{"title": e.Title, "message": orTitle(e), "priority": prio})
	return post(ctx, g.HTTP, strings.TrimRight(g.URL, "/")+"/message?token="+url.QueryEscape(g.Token), "application/json", body, nil)
}

// Webhook posts the event as JSON.
type Webhook struct {
	Label  string
	URL    string
	Header string // optional "Name: value"
	HTTP   *http.Client
}

func (w *Webhook) Name() string { return w.Label }

func (w *Webhook) Send(ctx context.Context, e core.Event) error {
	body, _ := json.Marshal(map[string]any{"type": e.Type, "title": e.Title, "message": e.Message, "time": time.Now().UTC().Format(time.RFC3339)})
	h := map[string]string{}
	if k, v, ok := strings.Cut(w.Header, ":"); ok {
		h[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return post(ctx, w.HTTP, w.URL, "application/json", body, h)
}

// Email sends through SMTP (STARTTLS when the server offers it).
type Email struct {
	Label    string
	Host     string
	Port     string
	User     string
	Password string
	From     string
	To       []string
}

func (m *Email) Name() string { return m.Label }

func (m *Email) Send(ctx context.Context, e core.Event) error {
	if len(m.To) == 0 {
		return errors.New("no recipients")
	}
	port := m.Port
	if port == "" {
		port = "587"
	}
	msg := "From: " + m.From + "\r\nTo: " + strings.Join(m.To, ", ") + "\r\nSubject: " + mime.QEncoding.Encode("utf-8", "[arrgo] "+oneLine(e.Title)) +
		"\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + text(e) + "\r\n"
	var auth smtp.Auth
	if m.User != "" {
		auth = smtp.PlainAuth("", m.User, m.Password, m.Host)
	}
	done := make(chan error, 1)
	go func() { done <- smtp.SendMail(net.JoinHostPort(m.Host, port), auth, m.From, m.To, []byte(msg)) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// oneLine replaces line breaks and other control characters with spaces: a title coming from
// a user (a request) must not be able to add mail headers.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// Script runs a program with the event in ARRGO_EVENT_* variables.
type Script struct {
	Label string
	Path  string
}

func (s *Script) Name() string { return s.Label }

func (s *Script) Send(ctx context.Context, e core.Event) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.Path)
	cmd.Env = append(os.Environ(), "ARRGO_EVENT_TYPE="+e.Type, "ARRGO_EVENT_TITLE="+e.Title, "ARRGO_EVENT_MESSAGE="+e.Message)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", s.Path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// scriptPath resolves a script notifier's program: it must live inside dir (/config/scripts),
// so that the web cannot be used to run any program on the system.
func scriptPath(dir, path string) (string, error) {
	if dir == "" {
		return "", errors.New("script notifiers are disabled")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("scripts must be inside %s", dir)
	}
	return real, nil
}

// Build creates a notifier from its settings. scriptDir is the only folder scripts may be run from.
func Build(c store.Component, scriptDir string) (core.Notifier, error) {
	req := func(keys ...string) error {
		for _, k := range keys {
			if c.Get(k) == "" {
				return fmt.Errorf("%s is required", k)
			}
		}
		return nil
	}
	switch c.Type {
	case "telegram":
		return &Telegram{Label: c.Name, Token: c.Get("token"), ChatID: c.Get("chat_id"), BaseURL: c.Get("api_url")}, req("token", "chat_id")
	case "discord":
		return &Discord{Label: c.Name, Webhook: c.Get("webhook")}, req("webhook")
	case "ntfy":
		return &Ntfy{Label: c.Name, Server: c.Get("server"), Topic: c.Get("topic"), Token: c.Get("token")}, req("topic")
	case "gotify":
		return &Gotify{Label: c.Name, URL: c.Get("url"), Token: c.Get("token")}, req("url", "token")
	case "webhook":
		return &Webhook{Label: c.Name, URL: c.Get("url"), Header: c.Get("header")}, req("url")
	case "email":
		return &Email{Label: c.Name, Host: c.Get("host"), Port: c.Get("port"), User: c.Get("user"), Password: c.Get("password"),
			From: c.Get("from"), To: strings.FieldsFunc(c.Get("to"), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })}, req("host", "from", "to")
	case "script":
		if err := req("path"); err != nil {
			return nil, err
		}
		p, err := scriptPath(scriptDir, c.Get("path"))
		if err != nil {
			return nil, err
		}
		return &Script{Label: c.Name, Path: p}, nil
	}
	return nil, fmt.Errorf("unknown notifier type %q", c.Type)
}

// Dispatcher sends events to the enabled notifiers subscribed to them, in the background.
type Dispatcher struct {
	App       store.App
	Log       *slog.Logger
	ScriptDir string // the folder script notifiers may run programs from

	mu    sync.Mutex
	cache []entry
	built bool
}

type entry struct {
	n      core.Notifier
	events map[string]bool
}

// Invalidate reloads the notifiers on the next event.
func (d *Dispatcher) Invalidate() {
	d.mu.Lock()
	d.built = false
	d.mu.Unlock()
}

func (d *Dispatcher) load(ctx context.Context) []entry {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.built {
		return d.cache
	}
	d.cache = nil
	comps, err := d.App.Components(ctx, store.TableNotifiers)
	if err != nil {
		return nil
	}
	for _, c := range comps {
		if !c.Enabled {
			continue
		}
		n, err := Build(c, d.ScriptDir)
		if err != nil {
			d.Log.Warn("notifier not usable", "notifier", c.Name, "err", err)
			continue
		}
		ev := map[string]bool{}
		for _, e := range c.Events {
			ev[e] = true
		}
		d.cache = append(d.cache, entry{n: n, events: ev})
	}
	d.built = true
	return d.cache
}

// Announce implements engine.Announcer. It never blocks the caller.
func (d *Dispatcher) Announce(ctx context.Context, e core.Event) {
	for _, en := range d.load(ctx) {
		if !en.events[e.Type] {
			continue
		}
		go func(n core.Notifier) {
			sctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := n.Send(sctx, e); err != nil {
				d.Log.Warn("notification failed", "notifier", n.Name(), "event", e.Type, "err", err)
			}
		}(en.n)
	}
}

// Test sends a test event through a notifier built from unsaved settings.
func Test(ctx context.Context, c store.Component, scriptDir string) error {
	n, err := Build(c, scriptDir)
	if err != nil {
		return err
	}
	return n.Send(ctx, core.Event{Type: core.EventTest, Title: "arrgo test notification", Message: "If you read this, " + c.Name + " works."})
}
