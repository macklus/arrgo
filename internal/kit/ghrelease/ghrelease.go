// Package ghrelease keeps files as assets of the releases of a GitHub repository, with a
// fine-grained token that has Contents: Read and write on that repository only. arrgo keeps
// the backups of its local catalogs there: assets take up to 2 GiB each, releases have no
// total quota, and downloading them costs nothing.
//
// The token is sent only to the API (and the upload host GitHub names); it never appears in
// an error.
package ghrelease

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// API is GitHub's REST API.
const API = "https://api.github.com"

// Client talks to one repository.
type Client struct {
	API   string // "" = API
	Repo  string // owner/name
	Token string
	HTTP  *http.Client // nil = a client without timeout (uploads and downloads take hours)
}

// Repository is what Check found.
type Repository struct {
	FullName string
	Private  bool
	// Expires is when the token stops working (zero when it never does or GitHub did not say).
	Expires time.Time
}

// Release is a release of the repository, with its assets.
type Release struct {
	ID          int64     `json:"id"`
	Tag         string    `json:"tag_name"`
	Name        string    `json:"name"`
	Body        string    `json:"body"`
	Draft       bool      `json:"draft"`
	CreatedAt   time.Time `json:"created_at"`
	PublishedAt time.Time `json:"published_at"`
	UploadURL   string    `json:"upload_url"`
	Assets      []Asset   `json:"assets"`
}

// Asset is a file of a release.
type Asset struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	State string `json:"state"` // uploaded, or starter for an upload that never finished
}

// Asset returns the uploaded asset called name.
func (r Release) Asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name && a.State != "starter" {
			return a, true
		}
	}
	return Asset{}, false
}

var reRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// ParseRepo accepts owner/name or the repository's address (https://github.com/owner/name,
// git@github.com:owner/name.git) and returns owner/name.
func ParseRepo(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
	if rest, ok := strings.CutPrefix(s, "git@github.com:"); ok {
		s = rest
	} else if u, err := url.Parse(s); err == nil && u.Host != "" {
		s = strings.Trim(u.Path, "/")
	}
	if !reRepo.MatchString(s) {
		return "", errors.New("enter the repository as owner/name, e.g. me/arrgo-catalogs")
	}
	return s, nil
}

func (c *Client) api() string {
	if c.API != "" {
		return strings.TrimRight(c.API, "/")
	}
	return API
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{}
}

// Error is an answer of GitHub other than a success.
type Error struct {
	Status  int
	Message string
	Op      string // the call, e.g. "DELETE /releases/assets/12"
}

func (e *Error) Error() string {
	switch e.Status {
	case http.StatusUnauthorized:
		return "GitHub refused the token (wrong, revoked or expired)"
	case http.StatusForbidden:
		if e.Message != "" {
			return "GitHub refused it: " + e.Message + " (the token needs Contents: Read and write on this repository)"
		}
		return "GitHub refused it: the token needs Contents: Read and write on this repository"
	case http.StatusNotFound:
		return "GitHub: not found (check owner/name, and that the token can reach this repository)"
	}
	msg := fmt.Sprintf("GitHub: HTTP %d", e.Status)
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.Op != "" {
		msg += " (" + e.Op + ")"
	}
	return msg
}

// NotFound tells a 404 apart.
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

func (c *Client) newRequest(ctx context.Context, method, url string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "arrgo")
	return req, nil
}

// do sends req and decodes a JSON answer into out (when not nil).
func (c *Client) do(req *http.Request, out any) (*http.Response, error) {
	resp, err := c.client().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the address is not secret, but keep errors short
		}
		return nil, fmt.Errorf("GitHub: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return resp, fmt.Errorf("GitHub: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &m)
		path := req.URL.Path
		if i := strings.Index(path, "/releases"); i >= 0 {
			path = path[i:] // the repository is known: keep the message short
		}
		return resp, &Error{Status: resp.StatusCode, Message: m.Message, Op: req.Method + " " + path}
	}
	if out != nil && len(body) > 0 {
		if err := json.Unmarshal(body, out); err != nil {
			return resp, fmt.Errorf("GitHub: unexpected answer: %w", err)
		}
	}
	return resp, nil
}

// RetryWait is the wait before repeating a call GitHub failed on its side (5xx); it grows
// with each try (shorter in tests).
var RetryWait = 3 * time.Second

// callTries is how many times a call that can be repeated safely is sent.
const callTries = 3

func (c *Client) call(ctx context.Context, method, p string, in, out any) (*http.Response, error) {
	var b []byte
	if in != nil {
		var err error
		if b, err = json.Marshal(in); err != nil {
			return nil, err
		}
	}
	// Reads, edits and deletions can be repeated; a creation is not (it could be made twice).
	tries := callTries
	if method == http.MethodPost {
		tries = 1
	}
	for try := 1; ; try++ {
		var body io.Reader
		if b != nil {
			body = bytes.NewReader(b)
		}
		req, err := c.newRequest(ctx, method, c.api()+"/repos/"+c.Repo+p, body)
		if err != nil {
			return nil, err
		}
		if in != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.do(req, out)
		var e *Error
		if err == nil || try >= tries || !errors.As(err, &e) || e.Status < 500 {
			return resp, err
		}
		select {
		case <-ctx.Done():
			return resp, err
		case <-time.After(time.Duration(try) * RetryWait):
		}
	}
}

// Check reads the repository: it exists, the token reaches it, and whether it is private.
// It fails when the repository has no commit yet (a release needs one to tag).
func (c *Client) Check(ctx context.Context) (Repository, error) {
	var r struct {
		FullName string `json:"full_name"`
		Private  bool   `json:"private"`
	}
	resp, err := c.call(ctx, http.MethodGet, "", nil, &r)
	if err != nil {
		return Repository{}, err
	}
	out := Repository{FullName: r.FullName, Private: r.Private}
	// "2027-01-01 00:00:00 UTC" for tokens that expire.
	if h := resp.Header.Get("GitHub-Authentication-Token-Expiration"); h != "" {
		for _, layout := range []string{"2006-01-02 15:04:05 MST", "2006-01-02 15:04:05 -0700"} {
			if t, err := time.Parse(layout, h); err == nil {
				out.Expires = t
				break
			}
		}
	}
	if _, err := c.call(ctx, http.MethodGet, "/commits?per_page=1", nil, nil); err != nil {
		var e *Error
		if errors.As(err, &e) && e.Status == http.StatusConflict {
			return out, errors.New("the repository is empty: create it with a README (a release needs a commit)")
		}
		return out, err
	}
	return out, nil
}

// CheckWrite proves the token can write releases: it creates a draft release and deletes it.
func (c *Client) CheckWrite(ctx context.Context) error {
	r, err := c.CreateRelease(ctx, "arrgo-write-test", "arrgo write test", "", true)
	if err != nil {
		return err
	}
	return c.DeleteRelease(ctx, r)
}

// Releases lists the releases, drafts included, newest first.
func (c *Client) Releases(ctx context.Context) ([]Release, error) {
	var all []Release
	for page := 1; page <= 10; page++ {
		var rs []Release
		if _, err := c.call(ctx, http.MethodGet, "/releases?per_page=100&page="+strconv.Itoa(page), nil, &rs); err != nil {
			return nil, err
		}
		all = append(all, rs...)
		if len(rs) < 100 {
			break
		}
	}
	return all, nil
}

// CreateRelease creates a release (a draft until Publish when draft is true); its tag is made
// on the default branch when it is published.
func (c *Client) CreateRelease(ctx context.Context, tag, name, body string, draft bool) (Release, error) {
	var r Release
	_, err := c.call(ctx, http.MethodPost, "/releases", map[string]any{"tag_name": tag, "name": name, "body": body, "draft": draft}, &r)
	return r, err
}

// Publish turns a draft into a published release.
func (c *Client) Publish(ctx context.Context, r Release) (Release, error) {
	var out Release
	_, err := c.call(ctx, http.MethodPatch, "/releases/"+strconv.FormatInt(r.ID, 10), map[string]any{"draft": false}, &out)
	return out, err
}

// DeleteRelease removes a release and, when it was published, its tag.
func (c *Client) DeleteRelease(ctx context.Context, r Release) error {
	if _, err := c.call(ctx, http.MethodDelete, "/releases/"+strconv.FormatInt(r.ID, 10), nil, nil); err != nil && !NotFound(err) {
		return err
	}
	if !r.Draft && r.Tag != "" {
		if _, err := c.call(ctx, http.MethodDelete, "/git/refs/tags/"+url.PathEscape(r.Tag), nil, nil); err != nil && !NotFound(err) {
			return err
		}
	}
	return nil
}

// DeleteAsset removes an asset.
func (c *Client) DeleteAsset(ctx context.Context, a Asset) error {
	_, err := c.call(ctx, http.MethodDelete, "/releases/assets/"+strconv.FormatInt(a.ID, 10), nil, nil)
	if NotFound(err) {
		return nil
	}
	return err
}

// Upload adds the asset name (size bytes read from body) to the release.
func (c *Client) Upload(ctx context.Context, r Release, name string, body io.Reader, size int64) (Asset, error) {
	up := r.UploadURL
	if i := strings.Index(up, "{"); i >= 0 {
		up = up[:i] // https://uploads.github.com/repos/o/r/releases/1/assets{?name,label}
	}
	if up == "" {
		return Asset{}, errors.New("GitHub gave no upload address for the release")
	}
	req, err := c.newRequest(ctx, http.MethodPost, up+"?name="+url.QueryEscape(name), body)
	if err != nil {
		return Asset{}, err
	}
	req.ContentLength = size
	req.Header.Set("Content-Type", "application/octet-stream")
	var a Asset
	_, err = c.do(req, &a)
	return a, err
}

// FileClient returns an HTTP client and a base address under which base+"/"+name downloads
// the asset name of the release r (prebuilt.Download reads catalogs that way). The token goes
// to the API only: GitHub answers with a redirect to its storage, followed without it.
func (c *Client) FileClient(r Release) (*http.Client, string) {
	assets := map[string]int64{}
	for _, a := range r.Assets {
		if a.State != "starter" {
			assets[a.Name] = a.ID
		}
	}
	base := c.client()
	next := base.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	return &http.Client{Transport: &assetTransport{c: c, assets: assets, next: next}, Timeout: base.Timeout}, "https://" + assetHost
}

// assetHost stands for the assets of one release in the addresses FileClient serves.
const assetHost = "release-assets.arrgo.invalid"

type assetTransport struct {
	c      *Client
	assets map[string]int64
	next   http.RoundTripper
}

func (t *assetTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != assetHost {
		return t.next.RoundTrip(req)
	}
	name := path.Base(req.URL.Path)
	id, ok := t.assets[name]
	if !ok {
		return &http.Response{StatusCode: http.StatusNotFound, Status: "404 Not Found", Body: io.NopCloser(strings.NewReader("")),
			Header: http.Header{}, Request: req}, nil
	}
	r, err := t.c.newRequest(req.Context(), http.MethodGet, t.c.api()+"/repos/"+t.c.Repo+"/releases/assets/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "application/octet-stream")
	return t.next.RoundTrip(r)
}
