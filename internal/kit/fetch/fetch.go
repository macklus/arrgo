// Package fetch does HTTP in tiers: tier 1 is a client with a browser TLS fingerprint
// (bogdanfinn/tls-client, Chrome profile); when a Cloudflare/DDoS-Guard challenge shows up,
// tier 2 asks trawl (Cloudflare challenges and captchas) through its POST /v1 API.
// The cookies and user agent of a solved challenge are stored per domain (cache.db) and
// reused by tier 1, so later requests skip the solver while the clearance lasts.
package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Solver is a client of trawl's API (the FlareSolverr protocol).
type Solver struct {
	URL  string // http://trawl:8191/v1
	HTTP *http.Client
}

type solverReq struct {
	Cmd        string `json:"cmd"`
	URL        string `json:"url"`
	MaxTimeout int    `json:"maxTimeout"`
}

// Cookie is a name/value pair returned by the solver.
type Cookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type solverResp struct {
	Status   string `json:"status"`
	Message  string `json:"message"`
	Solution struct {
		URL       string            `json:"url"`
		Status    int               `json:"status"`
		Response  string            `json:"response"`
		UserAgent string            `json:"userAgent"`
		Headers   map[string]string `json:"headers"`
		Cookies   []Cookie          `json:"cookies"`
	} `json:"solution"`
}

// Solution is what the solver returns.
type Solution struct {
	Status    int
	Body      string
	UserAgent string
	Cookies   []Cookie
}

// Solve resolves the challenge of url.
func (s *Solver) Solve(ctx context.Context, url string) (Solution, error) {
	var out Solution
	b, _ := json.Marshal(solverReq{Cmd: "request.get", URL: url, MaxTimeout: 60000})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(b))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	c := s.HTTP
	if c == nil {
		c = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return out, fmt.Errorf("solver: %w", err)
	}
	defer resp.Body.Close()
	var sr solverResp
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return out, fmt.Errorf("solver answer: %w", err)
	}
	if sr.Status != "ok" {
		return out, fmt.Errorf("solver: %s", sr.Message)
	}
	return Solution{Status: sr.Solution.Status, Body: sr.Solution.Response, UserAgent: sr.Solution.UserAgent, Cookies: sr.Solution.Cookies}, nil
}

// Get solves the challenge and returns the final page as a response.
func (s *Solver) Get(ctx context.Context, url string) (*http.Response, error) {
	sol, err := s.Solve(ctx, url)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: sol.Status, Body: io.NopCloser(strings.NewReader(sol.Body)),
		Header: http.Header{}, Request: &http.Request{Method: http.MethodGet}}, nil
}

// Doer sends one request (net/http.Client or the browser-fingerprint client).
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Session is what worked for a domain: cookies and user agent from a solved challenge.
type Session struct {
	Cookies   []Cookie
	UserAgent string
	Expires   time.Time
}

// Sessions stores sessions per domain (cache.db).
type Sessions interface {
	Load(ctx context.Context, domain string) (Session, bool)
	Save(ctx context.Context, domain string, s Session) error
}

// DefaultUserAgent matches the Chrome profile of the browser tier.
const DefaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36"

// Client tries tier 1 first and falls back to the solver when a challenge is detected.
type Client struct {
	Plain    Doer     // tier 1 client; nil = the browser client when available, else net/http
	Solver   *Solver  // nil = no solver
	Sessions Sessions // nil = no reuse of solved sessions
	// ClearanceTTL is how long solved cookies are reused (default 30 minutes).
	ClearanceTTL time.Duration
}

// Challenged detects Cloudflare / DDoS-Guard challenge pages.
func Challenged(resp *http.Response, body []byte) bool {
	if resp.StatusCode != 403 && resp.StatusCode != 503 && resp.StatusCode != 429 {
		return false
	}
	if strings.Contains(resp.Header.Get("Server"), "cloudflare") || resp.Header.Get("cf-mitigated") != "" {
		return true
	}
	s := string(body)
	return strings.Contains(s, "Just a moment") || strings.Contains(s, "cf-chl") || strings.Contains(s, "ddos-guard")
}

func (c *Client) tier1() Doer {
	if c.Plain != nil {
		return c.Plain
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// maxBody is the largest body Do buffers. Bigger answers fail with ErrTooLarge instead of
// being cut: large files go through Stream.
var maxBody = 64 << 20

// ErrTooLarge is returned by Do when a body is bigger than it buffers (64 MiB).
var ErrTooLarge = errors.New("response too large to buffer")

// prepare clones req for tier 1 with the stored session of its domain.
func prepare(ctx context.Context, req *http.Request, sess *Session) *http.Request {
	r := req.Clone(ctx)
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", DefaultUserAgent)
	}
	if sess != nil {
		if sess.UserAgent != "" {
			r.Header.Set("User-Agent", sess.UserAgent)
		}
		for _, ck := range sess.Cookies {
			r.AddCookie(&http.Cookie{Name: ck.Name, Value: ck.Value})
		}
	}
	return r
}

// send runs req on tier 1 with the stored session of its domain, buffering the body.
func (c *Client) send(ctx context.Context, req *http.Request, sess *Session) (*http.Response, []byte, error) {
	resp, err := c.tier1().Do(prepare(ctx, req, sess))
	if err != nil {
		return nil, nil, RedactErr(err)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBody)+1))
	resp.Body.Close()
	if err != nil {
		return nil, nil, RedactErr(err)
	}
	if len(body) > maxBody {
		return nil, nil, fmt.Errorf("%s: %w", Redact(req.URL.String()), ErrTooLarge)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, body, nil
}

func (c *Client) session(ctx context.Context, domain string) *Session {
	if c.Sessions != nil {
		if s, ok := c.Sessions.Load(ctx, domain); ok && time.Now().Before(s.Expires) {
			return &s
		}
	}
	return nil
}

// Do implements core.Fetcher.
func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	domain := req.URL.Hostname()
	resp, body, err := c.send(ctx, req, c.session(ctx, domain))
	if err != nil {
		return nil, err
	}
	if !Challenged(resp, body) || c.Solver == nil || req.Method != http.MethodGet {
		return resp, nil
	}
	sol, err := c.Solver.Solve(ctx, req.URL.String())
	if err != nil {
		return nil, fmt.Errorf("%s is behind a challenge and the solver failed: %w", domain, RedactErr(err))
	}
	ttl := c.ClearanceTTL
	if ttl == 0 {
		ttl = 30 * time.Minute
	}
	solved := Session{Cookies: sol.Cookies, UserAgent: sol.UserAgent, Expires: time.Now().Add(ttl)}
	if c.Sessions != nil && len(sol.Cookies) > 0 {
		_ = c.Sessions.Save(ctx, domain, solved)
	}
	// Retry with the clearance: the solver's browser may have wrapped XML/RSS in HTML,
	// the raw answer is better when it passes.
	if len(sol.Cookies) > 0 {
		if r2, b2, err := c.send(ctx, req, &solved); err == nil && !Challenged(r2, b2) {
			return r2, nil
		}
	}
	return &http.Response{StatusCode: sol.Status, Body: io.NopCloser(strings.NewReader(sol.Body)), Header: http.Header{},
		Request: req}, nil
}

// Stream sends a GET for a large file without buffering it and without an overall timeout:
// the body is cut only when nothing arrives for StreamIdle. The stored session of the domain
// is used; a challenge is solved once through Do and the request sent again.
// The caller closes the body.
func (c *Client) Stream(ctx context.Context, req *http.Request) (*http.Response, error) {
	domain := req.URL.Hostname()
	resp, err := streamOnce(ctx, req, c.session(ctx, domain))
	if err != nil || c.Solver == nil || req.Method != http.MethodGet || !challengeStatus(resp) {
		return resp, err
	}
	resp.Body.Close()
	r, err := c.Do(ctx, req)
	if err != nil {
		return nil, err
	}
	r.Body.Close()
	return streamOnce(ctx, req, c.session(ctx, domain))
}

// StreamIdle is how long Stream waits for the next bytes of a body.
var StreamIdle = 2 * time.Minute

// bulk is the client of Stream: timeouts for connecting and for the headers, none for the body.
var bulk = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	TLSHandshakeTimeout:   30 * time.Second,
	ResponseHeaderTimeout: time.Minute,
	IdleConnTimeout:       90 * time.Second,
	ForceAttemptHTTP2:     true,
}}

func streamOnce(ctx context.Context, req *http.Request, sess *Session) (*http.Response, error) {
	ctx, cancel := context.WithCancel(ctx)
	resp, err := bulk.Do(prepare(ctx, req, sess))
	if err != nil {
		cancel()
		return nil, RedactErr(err)
	}
	resp.Body = &idleBody{rc: resp.Body, cancel: cancel, t: time.AfterFunc(StreamIdle, cancel)}
	return resp, nil
}

// idleBody cancels the request when no bytes arrive for StreamIdle.
type idleBody struct {
	rc     io.ReadCloser
	cancel context.CancelFunc
	t      *time.Timer
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.rc.Read(p)
	if n > 0 {
		b.t.Reset(StreamIdle)
	}
	return n, RedactErr(err)
}

func (b *idleBody) Close() error {
	b.t.Stop()
	b.cancel()
	return b.rc.Close()
}

func challengeStatus(resp *http.Response) bool {
	if resp.StatusCode != 403 && resp.StatusCode != 503 && resp.StatusCode != 429 {
		return false
	}
	return strings.Contains(resp.Header.Get("Server"), "cloudflare") || resp.Header.Get("cf-mitigated") != "" ||
		strings.Contains(resp.Header.Get("Server"), "ddos-guard")
}

// RedactErr hides secrets in the URL of a *url.Error (net/http puts the whole request URL,
// API key included, in its errors). Other errors are returned as they are.
func RedactErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = Redact(ue.URL)
	}
	return err
}

// Redact hides secrets in a URL before it is logged: query values whose name looks like a
// key, token or passkey, Telegram bot tokens in the path, and the user information.
func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		if len(raw) > 60 {
			return raw[:60] + "…"
		}
		return raw
	}
	if u.User != nil {
		u.User = url.User("***")
	}
	if i := strings.Index(u.Path, "/bot"); i >= 0 { // api.telegram.org/bot<token>/method
		rest := u.Path[i+4:]
		if j := strings.IndexByte(rest, '/'); j > 0 {
			u.Path, u.RawPath = u.Path[:i+4]+"***"+rest[j:], ""
		}
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		for _, w := range []string{"key", "token", "pass", "auth", "secret", "sig", "hash"} {
			if strings.Contains(lk, w) {
				q.Set(k, "***")
				break
			}
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}
