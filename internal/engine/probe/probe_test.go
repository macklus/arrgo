package probe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const sample = `{"streams":[{"codec_type":"video","codec_name":"h264","width":1280,"height":720},
{"codec_type":"audio","codec_name":"aac","tags":{"language":"eng"}},{"codec_type":"audio","tags":{"language":"spa"}},
{"codec_type":"subtitle","tags":{"language":"eng"}},{"codec_type":"video","codec_name":"mjpeg","width":100,"height":100}],
"format":{"duration":"5400.5","bit_rate":"4000000"}}`

func TestParseAndRealQuality(t *testing.T) {
	s, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if s.Resolution() != 720 || s.Codec != "h264" || len(s.Audio) != 2 || s.Duration != 5400.5 {
		t.Fatalf("summary %+v", s)
	}
	for claimed, want := range map[string]string{"WEBDL-1080p": "WEBDL-720p", "Bluray-720p": "Bluray-720p", "": "WEBDL-720p"} {
		if got := RealQuality(claimed, s); got != want {
			t.Errorf("%q → %q, want %q", claimed, got, want)
		}
	}
	if RealQuality("DVD", Summary{Width: 720, Height: 480}) != "DVD" || RealQuality("WEBDL-720p", Summary{Width: 640, Height: 360}) != "SDTV" {
		t.Fatal("SD mapping")
	}
}

func TestReadWithFFprobe(t *testing.T) {
	p := &Prober{}
	if !p.Available() {
		t.Skip("ffprobe not installed")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	f := filepath.Join(t.TempDir(), "x.mkv")
	if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=1:size=1920x1080:rate=5", "-c:v", "mpeg4", f).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg cannot encode: %v %s", err, out)
	}
	s, err := p.Read(context.Background(), f)
	if err != nil || s.Resolution() != 1080 {
		t.Fatalf("%+v %v", s, err)
	}
	os.Remove(f)
}
