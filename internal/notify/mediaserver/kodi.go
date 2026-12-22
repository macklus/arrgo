package mediaserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/macklus/arrgo/internal/kit/fetch"
)

// Kodi rescans through JSON-RPC: VideoLibrary.Scan (or AudioLibrary.Scan) with a directory.
type Kodi struct {
	Label    string
	BaseURL  string // http://kodi:8080
	User     string
	Password string
	Maps     []PathMap
	Audio    bool // music library instead of video
	HTTP     *http.Client
}

func (k *Kodi) Name() string {
	if k.Label != "" {
		return k.Label
	}
	return "kodi"
}

func (k *Kodi) rpc(ctx context.Context, method string, params any) error {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(k.BaseURL, "/")+"/jsonrpc", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if k.User != "" {
		req.SetBasicAuth(k.User, k.Password)
	}
	resp, err := client(k.HTTP).Do(req)
	err = fetch.RedactErr(err)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("kodi %s: HTTP %d", method, resp.StatusCode)
	}
	var out struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("kodi %s: %w", method, err)
	}
	if out.Error != nil {
		return fmt.Errorf("kodi %s: %s", method, out.Error.Message)
	}
	return nil
}

// Notify asks Kodi to scan every path (a trailing slash marks a directory for Kodi).
func (k *Kodi) Notify(ctx context.Context, paths []string) error {
	method := "VideoLibrary.Scan"
	if k.Audio {
		method = "AudioLibrary.Scan"
	}
	for _, p := range paths {
		dir := strings.TrimRight(mapPath(p, k.Maps), "/") + "/"
		if err := k.rpc(ctx, method, map[string]any{"directory": dir}); err != nil {
			return err
		}
	}
	return nil
}

// Test pings Kodi.
func (k *Kodi) Test(ctx context.Context) error { return k.rpc(ctx, "JSONRPC.Ping", map[string]any{}) }
