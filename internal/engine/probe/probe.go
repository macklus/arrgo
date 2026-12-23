// Package probe reads the real properties of media files with ffprobe and maps them to a
// quality, so releases that lie about their resolution can be caught.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/macklus/arrgo/internal/kit/load"
	"github.com/macklus/arrgo/internal/media"
)

// Summary is the subset of ffprobe output arrgo keeps.
type Summary struct {
	Width     int      `json:"width,omitempty"`
	Height    int      `json:"height,omitempty"`
	Codec     string   `json:"codec,omitempty"`
	Duration  float64  `json:"duration,omitempty"`
	Audio     []string `json:"audio,omitempty"` // languages of the audio streams
	Subtitles []string `json:"subtitles,omitempty"`
	Bitrate   int64    `json:"bitrate,omitempty"`
}

// Resolution maps the frame size to 2160, 1080, 720 or 480.
func (s Summary) Resolution() int {
	w, h := s.Width, s.Height
	switch {
	case w >= 3200 || h >= 1800:
		return 2160
	case w >= 1700 || h >= 900:
		return 1080
	case w >= 1100 || h >= 600:
		return 720
	case w > 0:
		return 480
	}
	return 0
}

// Prober runs ffprobe.
type Prober struct {
	Path    string // ffprobe binary, default "ffprobe"
	Timeout time.Duration
}

// Available reports whether ffprobe can be run.
func (p *Prober) Available() bool {
	_, err := exec.LookPath(p.bin())
	return err == nil
}

func (p *Prober) bin() string {
	if p.Path != "" {
		return p.Path
	}
	return "ffprobe"
}

type ffprobeOut struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Tags      struct {
			Language string `json:"language"`
		} `json:"tags"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
		BitRate  string `json:"bit_rate"`
	} `json:"format"`
}

// Read runs ffprobe on path.
func (p *Prober) Read(ctx context.Context, path string) (Summary, error) {
	var s Summary
	to := p.Timeout
	if to == 0 {
		to = time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.bin(), "-v", "error", "-print_format", "json", "-show_streams", "-show_format", path)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	err := cmd.Start()
	if err == nil {
		load.Lower(cmd.Process.Pid) // a library of files is probed in the background
		err = cmd.Wait()
	}
	out := buf.Bytes()
	if err != nil {
		return s, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}
	return Parse(out)
}

// Parse reads ffprobe's JSON output.
func Parse(out []byte) (Summary, error) {
	var s Summary
	var o ffprobeOut
	if err := json.Unmarshal(out, &o); err != nil {
		return s, fmt.Errorf("ffprobe output: %w", err)
	}
	for _, st := range o.Streams {
		switch st.CodecType {
		case "video":
			if s.Width == 0 && st.CodecName != "mjpeg" && st.CodecName != "png" {
				s.Width, s.Height, s.Codec = st.Width, st.Height, st.CodecName
			}
		case "audio":
			s.Audio = append(s.Audio, st.Tags.Language)
		case "subtitle":
			s.Subtitles = append(s.Subtitles, st.Tags.Language)
		}
	}
	s.Duration, _ = strconv.ParseFloat(o.Format.Duration, 64)
	s.Bitrate, _ = strconv.ParseInt(o.Format.BitRate, 10, 64)
	return s, nil
}

// RealQuality corrects the resolution part of a claimed video quality with the probed one:
// "WEBDL-1080p" probed at 720 lines becomes "WEBDL-720p". Non-video qualities are kept.
func RealQuality(claimed string, s Summary) string {
	res := s.Resolution()
	if res == 0 {
		return claimed
	}
	if claimed == "DVD" && res <= 480 {
		return "DVD"
	}
	if res == 480 {
		return "SDTV"
	}
	src, _, ok := strings.Cut(claimed, "-")
	if !ok {
		src = "WEBDL"
	}
	return src + "-" + strconv.Itoa(res) + "p"
}

// Probe implements engine.Prober: it returns a JSON summary and the real quality of a video
// file given the claimed one. Music and books are not probed.
func (p *Prober) Probe(ctx context.Context, path, claimed string) (string, string, error) {
	if !media.VideoExt[strings.ToLower(filepath.Ext(path))] {
		return "", claimed, nil
	}
	s, err := p.Read(ctx, path)
	if err != nil {
		return "", claimed, err
	}
	b, _ := json.Marshal(s)
	return string(b), RealQuality(claimed, s), nil
}
