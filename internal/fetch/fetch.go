// Package fetch does HTTP in tiers: plain (and browser fingerprint)
// → trawl/Byparr/FlareSolverr through their common POST /v1 API when a challenge shows up.
package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Solver is a client of the FlareSolverr-compatible API (trawl, Byparr).
type Solver struct {
	URL  string // http://trawl:8191/v1
	HTTP *http.Client
}

type solverReq struct {
	Cmd        string `json:"cmd"`
	URL        string `json:"url"`
	MaxTimeout int    `json:"maxTimeout"`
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
		Cookies   []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"cookies"`
	} `json:"solution"`
}

// Get solves the challenge and returns the final body.
func (s *Solver) Get(ctx context.Context, url string) (*http.Response, error) {
	b, _ := json.Marshal(solverReq{Cmd: "request.get", URL: url, MaxTimeout: 60000})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	c := s.HTTP
	if c == nil {
		c = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var sr solverResp
	if err := json.NewDecoder(resp.Body).Decode(&sr); err != nil {
		return nil, err
	}
	if sr.Status != "ok" {
		return nil, fmt.Errorf("solver: %s", sr.Message)
	}
	return &http.Response{
		StatusCode: sr.Solution.Status,
		Body:       io.NopCloser(strings.NewReader(sr.Solution.Response)),
		Header:     http.Header{},
		Request:    &http.Request{Method: http.MethodGet},
	}, nil
}

// Client tries without the solver first and falls back to it when a challenge is detected.
type Client struct {
	Plain  *http.Client // tier 1 client
	Solver *Solver      // nil = no solver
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

func (c *Client) Do(ctx context.Context, req *http.Request) (*http.Response, error) {
	plain := c.Plain
	if plain == nil {
		plain = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := plain.Do(req.WithContext(ctx))
	if err != nil {
		return nil, err
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if Challenged(resp, body) && c.Solver != nil && req.Method == http.MethodGet {
		return c.Solver.Get(ctx, req.URL.String())
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}
