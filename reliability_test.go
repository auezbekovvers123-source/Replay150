package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func ff(args ...string) *exec.Cmd { return exec.Command("ffmpeg", args...) }
func synthetic(t *testing.T, r *ring, d int) {
	a := r.captureArgs(defaults, 1, time.Now())
	cmd := ff("-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("color=blue:s=160x90:r=30:d=%d", d), "-f", "lavfi", "-i", fmt.Sprintf("sine=duration=%d:sample_rate=48000", d), "-map", "0:v", "-map", "1:a", "-c:v", "libx264", "-threads", "1", "-preset", "ultrafast", "-g", "30", "-bf", "0", "-c:a", "aac", "-pat_period", "9999", "-f", "mpegts", "-muxdelay", "0", "-pes_payload_size", "0", "-mpegts_flags", "+initial_discontinuity", "-output_ts_offset", a[len(a)-2], "pipe:1")
	cmd.Stderr = os.Stderr
	b, e := cmd.Output()
	if e != nil {
		t.Fatal(e)
	}
	if e = r.read(bytes.NewReader(b)); e != io.EOF {
		t.Fatal(e)
	}
}
func TestNoHeaderClip(t *testing.T) {
	r := &ring{}
	b := make([]byte, 188*4)
	for n := 0; n < len(b); n += 188 {
		b[n] = 71
		b[n+1] = 64
	}
	b[1] = 0x40
	b[2] = 17
	r.read(bytes.NewReader(b))
	if len(r.chunks) != 0 {
		t.Fatal("false readiness")
	}
	path := filepath.Join(t.TempDir(), "bad.mp4")
	if r.save(path, ff) == nil {
		t.Fatal("empty success")
	}
	if _, e := os.Stat(strings.TrimSuffix(path, "mp4") + "ts"); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestResumeQueue(t *testing.T) {
	r := &ring{seconds: 15}
	dir := t.TempDir()
	jobs := make(chan saveJob, 3)
	done := make(chan saveResult, 3)
	for i := 1; i <= 3; i++ {
		synthetic(t, r, 7)
		path := filepath.Join(dir, fmt.Sprintf("%d.mp4", i))
		jobs <- r.job(path, path, ff)
	}
	close(jobs)
	go saveWorker(jobs, done)
	for _, want := range []float64{6, 12, 15} {
		res := <-done
		if res.err != nil {
			t.Fatal(res.err)
		}
		b, e := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=duration", "-of", "csv=p=0", res.name).Output()
		times := strings.Fields(string(b))
		t.Log(want, times)
		if e != nil || len(times) != 2 {
			t.Fatal(e)
		}
		for _, v := range times {
			x, e := strconv.ParseFloat(v, 64)
			if e != nil || x < want-.25 || x > want+.25 {
				t.Fatal(v)
			}
		}
		if b, e = ff("-v", "error", "-xerror", "-i", res.name, "-f", "null", "-").CombinedOutput(); e != nil {
			t.Fatal(string(b))
		}
	}
	if r.readers != 0 {
		t.Fatal("leaked pin")
	}
}
func TestConfigConflict(t *testing.T) {
	current := defaults
	current.Source = 1
	stale := defaults
	stale.FPS = 60
	called := false
	q := request{base: defaults, cfg: stale}
	if q.commit(current, func(settings) error { called = true; return nil }) == nil || called {
		t.Fatal("stale update accepted")
	}
	c := defaults
	c.Notice = 0
	c.SaveSound = 0
	c.SaveKey = 9
	c.Folder = "test"
	c.Updates = true
	if c.recording() != defaults.recording() {
		t.Fatal("needless reset")
	}
	c.SaveKey = 4
	if c.valid() {
		t.Fatal("reserved shortcut accepted")
	}
}

func TestSampleAndAudio(t *testing.T) {
	r := &ring{}
	synthetic(t, r, 3)
	if e := r.sample(ff); e != nil {
		t.Fatal(e)
	}
	var sent int64
	for _, ms := range []time.Duration{10, 20, 250, 251, 500, 1000} {
		sent += dueBlocks(audioReserve+ms*time.Millisecond, sent)
	}
	if sent != 100 { t.Fatal(sent) }
	for i,want := range []int{2,4,8,16,20,20,20} {
		if captureDelay(i+1)!=time.Duration(want)*time.Second { t.Fatal(i) }
	}
}

func TestTwoHoursAccelerated(t *testing.T) {
	// Reuse the same encoded GOP to exercise eviction, not GPU throughput.
	tmp := &ring{}
	synthetic(t, tmp, 2)
	raw := tmp.chunks[0]
	if len(raw) < 188 {
		t.Fatal("no PAT")
	}
	stream := make([]io.Reader, 7201)
	for i := range stream {
		stream[i] = bytes.NewReader(raw)
	}
	for _, limit := range []int{0, 64_000_000} {
		r := ring{limit: limit, seconds: 150, chunkBytes: 580000}
		if r.read(io.MultiReader(stream...)) != io.EOF {
			t.Fatal("stream")
		}
		if r.completed != 7200 || limit == 0 && len(r.chunks) != 150 || limit > 0 && r.allocated > limit {
			t.Fatal(r.completed, len(r.chunks), r.allocated)
		}
		t.Logf("segments=%d retained=%d capacity=%d", r.completed, len(r.chunks), r.allocated)
		for i := range stream {
			stream[i] = bytes.NewReader(raw)
		}
	}
}

func TestTrimAndMissingFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	src := filepath.Join(dir, "source.mp4")
	out := filepath.Join(dir, "copy.mp4")
	r := &ring{limit: 16 << 20}
	synthetic(t, r, 4)
	if err := r.snapshot(src, ff)(); err != nil {
		t.Fatal(err)
	}
	if err := trimMP4(src, out, 0, 2, ff); err != nil {
		t.Fatal(err)
	}
	if err := trimMP4(src, out, 0, 1, ff); !os.IsExist(err) {
		t.Fatalf("collision: %v", err)
	}
	if err := trimMP4(src+".missing", out+".mp4", 0, 1, ff); err == nil {
		t.Fatal("missing input accepted")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatalf("unexpected files %v %v", files, err)
	}
}

func TestFullAudioReplay(t *testing.T) {
	r := &ring{seconds: 150}
	synthetic(t, r, 154)
	if len(r.chunks) != 150 {
		t.Fatalf("buffered %d", len(r.chunks))
	}
	out := filepath.Join(t.TempDir(), "full.mp4")
	start := time.Now()
	if e := r.save(out, ff); e != nil {
		t.Fatal(e)
	}
	t.Log("synthetic save", time.Since(start))
	data, e := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type,duration", "-of", "csv=p=0", out).Output()
	t.Log(string(data))
	if e != nil || !strings.Contains(string(data), "audio") || !strings.Contains(string(data), "video") {
		t.Fatal("missing stream")
	}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Split(line, ",")
		d, e := strconv.ParseFloat(fields[len(fields)-1], 64)
		if e != nil || d < 149 || d > 151 {
			t.Fatal(line)
		}
	}
}

func TestSaveDuringEviction(t *testing.T) {
	r := &ring{seconds: 2}
	synthetic(t, r, 4)
	first := r.chunks[0]
	before := append([]byte(nil), first...)
	save := r.snapshot(filepath.Join(t.TempDir(), "pinned.mp4"), ff)
	synthetic(t, r, 5)
	if !bytes.Equal(first, before) || r.retired == nil {
		t.Fatal("evicted snapshot was modified or discarded")
	}
	if err := save(); err != nil {
		t.Fatal(err)
	}
	synthetic(t, r, 2)
	if r.retired != nil || r.readers != 0 {
		t.Fatal("released buffer was not reclaimed")
	}
}

func TestFastProbeKeepsBothTracks(t *testing.T) {
	src, err := ff("-v", "error", "-f", "lavfi", "-i", "color=s=160x90:d=3",
		"-f", "lavfi", "-i", "sine=duration=3:sample_rate=48000",
		"-map", "0:v", "-map", "1:a", "-map", "1:a", "-c:v", "libx264", "-threads", "1",
		"-c:a", "aac", "-f", "mpegts", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "dual.mp4")
	if err := writeMP4(path, bytes.NewReader(src), ff); err != nil {
		t.Fatal(err)
	}
	tracks, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=codec_name", "-of", "csv=p=0", path).Output()
	if err != nil || strings.Count(string(tracks), "aac") != 2 {
		t.Fatal(string(tracks), err)
	}
}

func TestShortClipPreservesBuffer(t *testing.T) {
	r := &ring{seconds: 30}
	synthetic(t, r, 6)
	test := &clipTest{}
	if test.progress(r) != 0 || test.progress(&ring{}) != -1 { t.Fatal("invalid start") }
	synthetic(t, r, 23)
	before, _, _, _ := r.stats()
	if test.progress(r) < testSeconds { t.Fatal("missing new segments") }
	path := filepath.Join(t.TempDir(), "test.mp4")
	if err := r.snapshotTail(path, ff, testSeconds)(); err != nil { t.Fatal(err) }
	data, err := exec.Command("ffprobe","-v","error","-show_entries","format=duration","-of","csv=p=0",path).Output()
	duration, parse := strconv.ParseFloat(strings.TrimSpace(string(data)),64)
	after, _, _, _ := r.stats()
	if err != nil || parse != nil || duration < 19.8 || duration > 20.2 || before != after || after <= testSeconds {
		t.Fatal(before,after,duration,err,parse)
	}
}

func TestMixedFrameRateReplay(t *testing.T) {
	r := &ring{seconds: 30}
	for _, fps := range []int{60,30,60} {
		_, _, offset, _ := r.stats()
		cmd := ff("-v","error","-f","lavfi","-i",fmt.Sprintf("testsrc2=s=160x90:r=%d:d=4",fps),
			"-f","lavfi","-i","sine=duration=4:sample_rate=48000","-map","0:v","-map","1:a",
			"-c:v","libx264","-threads","1","-preset","ultrafast","-g",strconv.Itoa(fps),"-bf","0",
			"-c:a","aac","-pat_period","9999","-f","mpegts","-muxdelay","0","-pes_payload_size","0",
			"-mpegts_flags","+initial_discontinuity","-output_ts_offset",strconv.FormatInt(offset,10),"pipe:1")
		data, err := cmd.Output()
		if err != nil { t.Fatal(err) }
		if err := r.read(bytes.NewReader(data)); err != io.EOF { t.Fatal(err) }
	}
	file := filepath.Join(t.TempDir(),"adaptive.mp4")
	if err := r.save(file, ff); err != nil { t.Fatal(err) }
	data, err := exec.Command("ffprobe","-v","error","-count_frames","-select_streams","v:0","-show_entries","stream=nb_read_frames","-of","csv=p=0",file).Output()
	if err != nil || strings.TrimSpace(string(data)) != "450" { t.Fatal("expected 3 complete seconds per rate",string(data),err) }
	if output, err := ff("-v","error","-xerror","-i",file,"-map","0:v","-map","0:a","-f","null","-").CombinedOutput(); err != nil {
		t.Fatal(string(output),err)
	}
}
