package main

import (
	"time"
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
			a := strings.Join(c.args(17, time.Now()), " ")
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
	a := c.args(1, time.Now())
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
	if e != nil || strings.Contains(string(b), "audio") || !strings.Contains(string(b), "duration=15.983333") || !strings.Contains(string(b), "60/1") {
		t.Fatal(e)
	}
}

func TestRadeon(t *testing.T) {
	c := defaults
	for _, audio := range []int{0, 128} {
		c.AudioKbps = audio
		c.Encoder = radeon
		amd := strings.Join(c.args(456, time.Now()), " ")
		for _, want := range []string{"vendor_id=0x1002", ",scale_d3d11=format=nv12[v]", "=30", "-c:v h264_amf", "-g 30", "-rc cbr", "hwnd=456:"} {
			if !strings.Contains(amd, want) {
				t.Fatal(amd)
			}
		}
		if strings.Contains(amd, "nvenc") || strings.Contains(amd, "-no-scenecut") || strings.Contains(amd, "pipe:0") != (audio > 0) {
			t.Fatal(amd)
		}
		c.Encoder = 0
		nv := strings.Join(c.args(456, time.Now()), " ")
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
		args := strings.Join(c.args(10, time.Now()), " ")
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
}

func TestAdaptiveRecording(t *testing.T) {
	c := defaults
	if c.Adaptive != 0 { t.Fatal("adaptive must be opt-in") }
	var fixed adaptiveRate
	for i := 0; i < 10; i++ {
		if fixed.observe(c, 0.4, false) { t.Fatal("fixed rate changed") }
	}
	c.Adaptive = 2
	if c.valid() { t.Fatal("invalid adaptive setting") }
	c.Adaptive = 1
	path := filepath.Join(t.TempDir(), "adaptive.json")
	if c.store(path) != nil || loadSettings(path) != c { t.Fatal("persistence") }
	for start, floor := range map[int]int{60:30,45:30,30:24,24:24} {
		c.FPS = start
		var a adaptiveRate
		for _, speed := range []float64{0.7,0.8,0.5,1} {
			if a.observe(c,speed,false) { t.Fatal("transient slowdown") }
		}
		if a.observe(c,0.6,true) || a.observe(c,0.6,false) { t.Fatal("busy interval counted") }
		if a.observe(c,0.6,false) != (start != 24) || a.fps(c) != floor { t.Fatal(start,a) }
		if start == 24 { continue }
		for i:=0; i<5; i++ {
			if a.observe(c,1,false) != (i==4) { t.Fatal("recovery",i) }
		}
		if a.fps(c) != start { t.Fatal("selected fps not restored") }
		a.observe(c,0.6,false)
		a.observe(c,0.6,false)
		for i:=0; i<10; i++ {
			if a.observe(c,1,false) { t.Fatal("repeated recovery") }
		}
		if a.fps(c) != floor { t.Fatal("floor") }
	}
}
