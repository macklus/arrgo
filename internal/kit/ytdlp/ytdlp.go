// Package ytdlp runs yt-dlp (https://github.com/yt-dlp/yt-dlp), the program arrgo uses to list
// and download videos from YouTube and the other sites it supports.
package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrMissing means yt-dlp is not installed.
var ErrMissing = errors.New("yt-dlp is not installed (it is part of the arrgo image; elsewhere install it or put it in the tools folder)")

// Binary returns the yt-dlp program: inside tools when given, else from PATH.
func Binary(tools string) (string, error) {
	if tools != "" {
		p := filepath.Join(tools, "yt-dlp")
		if _, err := exec.LookPath(p); err == nil {
			return p, nil
		}
	}
	p, err := exec.LookPath("yt-dlp")
	if err != nil {
		return "", ErrMissing
	}
	return p, nil
}

// Entry is one video of a listing.
type Entry struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	URL        string  `json:"url"`
	Duration   float64 `json:"duration"`
	UploadDate string  `json:"upload_date"` // YYYYMMDD, often missing in flat listings
	Channel    string  `json:"channel"`
	Uploader   string  `json:"uploader"`
	Size       int64   `json:"filesize_approx"`
}

// Uploaded returns the upload date (zero when unknown).
func (e Entry) Uploaded() time.Time {
	t, _ := time.Parse("20060102", e.UploadDate)
	return t
}

// List reads a channel, playlist or search ("ytsearch20:words") without downloading.
// start and end are 1-based positions in the listing (0 = from the first / to the last).
func List(ctx context.Context, tools, target string, start, end int) ([]Entry, error) {
	bin, err := Binary(tools)
	if err != nil {
		return nil, err
	}
	args := []string{"--flat-playlist", "--dump-single-json", "--no-warnings", "--ignore-errors"}
	if start > 0 {
		args = append(args, "--playlist-start", fmt.Sprint(start))
	}
	if end > 0 {
		args = append(args, "--playlist-end", fmt.Sprint(end))
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, append(args, "--", target)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil && out.Len() == 0 {
		return nil, fmt.Errorf("yt-dlp: %w: %s", err, lastLine(errb.String()))
	}
	var res struct {
		Entries []Entry `json:"entries"`
		Channel string  `json:"channel"`
		Title   string  `json:"title"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		return nil, fmt.Errorf("yt-dlp output: %w", err)
	}
	for i := range res.Entries {
		if res.Entries[i].Channel == "" {
			res.Entries[i].Channel = res.Channel
		}
	}
	return res.Entries, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}
