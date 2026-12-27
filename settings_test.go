package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := defaults
	for i, vs := range choices {
		for _, n := range vs {
			*c.fields()[i] = n
			if err := c.store(path); err != nil || loadSettings(path) != c {
				t.Fatal(c, err)
			}
			a := strings.Join(c.args(17), " ")
			if strings.Contains(a, "pipe:0") != (c.AudioKbps != 0) || !strings.Contains(a, "-g "+strconv.Itoa(c.FPS)+" ") {
				t.Fatal(a)
			}
		}
	}
	os.WriteFile(path, []byte(`{"FPS":0}`), 0600)
	if loadSettings(path).AudioKbps != 0 {
		t.Fatal("invalid settings")
	}
}
func TestSilent60(t *testing.T) {
	d := t.TempDir()
	c := defaults
	c.FPS = 60
	c.Mbps = 6
	c.Seconds = 15
	c.AudioKbps = 0
	c.Cursor = 1
	a := c.args(1)
	var args []string
	for i, v := range a {
		if v == "-filter_complex" {
			args = a[i:]
			break
		}
	}
	args[1] = "color=blue:size=320x180:rate=60:duration=18[v]"
	args = append([]string{"-v", "error", "-filter_complex", args[1], "-map", "[v]", "-c:v", "libx264", "-preset", "ultrafast", "-threads", "2"}, args[12:]...)
	cmd := exec.Command("ffmpeg", args...)
	cmd.Stderr = os.Stderr
	src, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	r := ring{seconds: c.Seconds, chunkBytes: c.bytesPerSecond() * 9 / 8}
	if r.read(src) != io.EOF || cmd.Wait() != nil || len(r.chunks) != 15 {
		t.Fatal(len(r.chunks))
	}
	p := filepath.Join(d, "clip.mp4")
	if e = r.save(p, func(args ...string) *exec.Cmd { return exec.Command("ffmpeg", args...) }); e != nil {
		t.Fatal(e)
	}
	b, e := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,r_frame_rate,duration", p).Output()
	t.Log(string(b))
	if e != nil || strings.Contains(string(b), "audio") || !strings.Contains(string(b), "duration=15.000000") || !strings.Contains(string(b), "60/1") {
		t.Fatal(e)
	}
}

func TestRadeon(t *testing.T) {
	c := defaults
	for _, audio := range []int{0, 128} {
		c.AudioKbps = audio
		c.Encoder = radeon
		amd := strings.Join(c.args(456), " ")
		for _, want := range []string{"vendor_id=0x1002", "scale_d3d11=format=nv12[v]", "-c:v h264_amf", "-g 30", "-rc cbr", "hwnd=456:"} {
			if !strings.Contains(amd, want) {
				t.Fatal(amd)
			}
		}
		if strings.Contains(amd, "nvenc") || strings.Contains(amd, "-no-scenecut") || strings.Contains(amd, "pipe:0") != (audio > 0) {
			t.Fatal(amd)
		}
		c.Encoder = 0
		nv := strings.Join(c.args(456), " ")
		if !strings.Contains(nv, "h264_nvenc") || !strings.Contains(nv, "0x10de") || strings.Contains(nv, "h264_amf") {
			t.Fatal(nv)
		}
	}
}

func TestStudioOptions(t *testing.T) {
	c := defaults
	c.Codec = 1
	c.Mic = 1
	c.Source = 1
	c.SaveKey = 7
	c.GameKey = 8
	c.Updates = true
	for _, enc := range []int{0, 1} {
		c.Encoder = enc
		args := strings.Join(c.args(10), " ")
		for _, want := range []string{"-ac 4", "-map [mic]", "-map [game]", []string{"hevc_nvenc", "hevc_amf"}[enc]} {
			if !strings.Contains(args, want) {
				t.Fatal(args)
			}
		}
	}
	path := filepath.Join(t.TempDir(), "config")
	if c.store(path) != nil || loadSettings(path) != c {
		t.Fatal("persistence")
	}
	c.SaveKey = 13
	if c.valid() {
		t.Fatal("bad shortcut")
	}
	if !newer("v2.1.0") || newer("v2.0.0") || newer("v0.1.0") || newer("v2.0.0-beta.1") {
		t.Fatal("release filter")
	}
}
