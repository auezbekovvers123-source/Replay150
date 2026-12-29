package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeSpeaker plays into nothing at normal speed.
type fakeSpeaker struct {
	clock  watch
	mu     sync.Mutex
	queued float64
	loud   bool
	closed bool
	paused bool
}

func (s *fakeSpeaker) write(b []byte) bool {
	s.mu.Lock()
	first := s.queued == 0
	s.queued += float64(len(b)) / 4 / soundRate
	for _, v := range b {
		s.loud = s.loud || v != 0
	}
	s.mu.Unlock()
	if first && !s.isPaused() {
		s.clock.run(true)
	}
	for {
		s.mu.Lock()
		room, closed := s.queued-s.clock.seconds() < 0.24, s.closed
		s.mu.Unlock()
		if closed {
			return false
		}
		if room {
			return true
		}
		time.Sleep(2 * time.Millisecond)
	}
}
func (s *fakeSpeaker) played() float64 { return s.clock.seconds() }
func (s *fakeSpeaker) isPaused() bool  { s.mu.Lock(); defer s.mu.Unlock(); return s.paused }
func (s *fakeSpeaker) pause(on bool) {
	s.mu.Lock()
	s.paused = on
	s.mu.Unlock()
	s.clock.run(!on)
}
func (s *fakeSpeaker) close() { s.mu.Lock(); s.closed = true; s.mu.Unlock() }

func testPlayer(t *testing.T, last **fakeSpeaker) (*player, *int) {
	pictures := 0
	var mu sync.Mutex
	p := &player{volume: 100,
		command: func(ctx context.Context, args ...string) *exec.Cmd {
			return exec.CommandContext(ctx, "ffmpeg", args...)
		},
		sound:  func() (speaker, error) { *last = &fakeSpeaker{}; return *last, nil },
		notify: func() { mu.Lock(); pictures++; mu.Unlock() },
	}
	t.Cleanup(p.close)
	return p, &pictures
}
func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}
func testClip(t *testing.T, args ...string) string {
	path := filepath.Join(t.TempDir(), "clip.mp4")
	if out, err := exec.Command("ffmpeg", append(append([]string{"-v", "error"}, args...), path)...).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	return path
}

func TestPlayerPlaysSeeksAndEnds(t *testing.T) {
	path := testClip(t, "-f", "lavfi", "-i", "testsrc=s=640x360:r=30:d=3", "-f", "lavfi", "-i", "sine=d=3", "-f", "lavfi", "-i", "sine=f=900:d=3", "-map", "0", "-map", "1", "-map", "2", "-c:v", "mpeg4", "-c:a", "aac")
	var out *fakeSpeaker
	p, _ := testPlayer(t, &out)
	p.open(path, 320, 180)
	waitFor(t, "first picture", p.ready)
	if p.facts.tracks != 2 || p.facts.seconds < 2.9 {
		t.Fatalf("%+v", p.facts)
	}
	waitFor(t, "progress", func() bool { _, _, at, _ := p.status(); return at > 0.3 })
	if !p.look(func(pix []byte, w, h int) {
		if len(pix) != 320*180*4 {
			t.Error(len(pix))
		}
	}) || !out.loud {
		t.Error("no picture or sound")
	}
	p.pause(true)
	_, _, a, _ := p.status()
	time.Sleep(150 * time.Millisecond)
	if _, paused, b, _ := p.status(); !paused || b-a > 0.02 {
		t.Error("kept playing while paused", a, b)
	}
	p.seek(2)
	waitFor(t, "seek while paused", func() bool { _, _, at, _ := p.status(); return at >= 2 && at < 2.1 })
	p.resize(160, 90)
	waitFor(t, "resize", func() bool { ok := false; p.look(func(_ []byte, w, h int) { ok = w == 160 && h == 90 }); return ok })
	p.useTrack(1)
	p.pause(false)
	waitFor(t, "end", func() bool { s, _, _, _ := p.status(); return s == playEnded })
	p.pause(false)
	waitFor(t, "replay from the start", func() bool { s, _, at, _ := p.status(); return s == playReady && at < 1 })
	p.close()
	if p.active() || os.Remove(path) != nil {
		t.Error("clip still held after close")
	}
}

// Mashing every control must never deadlock or fail.
func TestPlayerSurvivesButtonMashing(t *testing.T) {
	path := testClip(t, "-f", "lavfi", "-i", "testsrc=s=320x180:r=60:d=2", "-f", "lavfi", "-i", "sine=d=2", "-c:v", "mpeg4", "-c:a", "aac")
	var out *fakeSpeaker
	p, _ := testPlayer(t, &out)
	done := make(chan bool)
	go func() {
		for i := 0; i < 30; i++ {
			switch i % 6 {
			case 0:
				p.open(path, 160, 90)
			case 1:
				p.pause(i%4 == 1)
			case 2:
				p.seek(float64(i%5) - 1)
			case 3:
				p.resize(100+i*2, 80)
			case 4:
				p.useTrack(i % 3)
			case 5:
				p.close()
			}
			time.Sleep(time.Duration(i%7) * 8 * time.Millisecond)
		}
		done <- true
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("stuck")
	}
	p.open(path, 160, 90)
	waitFor(t, "still works", p.ready)
}

func TestPlayerSilentAndDamagedClips(t *testing.T) {
	var out *fakeSpeaker
	p, _ := testPlayer(t, &out)
	p.open(testClip(t, "-f", "lavfi", "-i", "testsrc=s=320x180:r=30:d=1", "-c:v", "mpeg4"), 160, 90)
	waitFor(t, "silent clip end", func() bool { s, _, _, _ := p.status(); return s == playEnded })
	bad := filepath.Join(t.TempDir(), "bad.mp4")
	os.WriteFile(bad, []byte("not a video"), 0600)
	p.open(bad, 160, 90)
	waitFor(t, "damaged clip", func() bool { s, _, _, _ := p.status(); return s == playFailed && p.failure() != nil })
}

// A jump returns at once. Closing the old decoder happens in the background.
func TestSeekNeverBlocks(t *testing.T) {
	path := testClip(t, "-f", "lavfi", "-i", "testsrc=s=1280x720:r=60:d=6", "-f", "lavfi", "-i", "sine=d=6", "-c:v", "libx264", "-preset", "ultrafast", "-g", "60", "-c:a", "aac")
	var out *fakeSpeaker
	p, _ := testPlayer(t, &out)
	open := p.sound
	p.sound = func() (speaker, error) { time.Sleep(60 * time.Millisecond); return open() } // A slow device.
	p.open(path, 640, 360)
	waitFor(t, "first picture", p.ready)
	var worst time.Duration
	for i := 0; i < 8; i++ {
		start := time.Now()
		p.seek(float64(i % 5))
		worst = max(worst, time.Since(start))
		waitFor(t, "picture", func() bool { return p.look(func([]byte, int, int) {}) })
		time.Sleep(30 * time.Millisecond)
	}
	if worst > 30*time.Millisecond {
		t.Fatal("seek held up the window for", worst)
	}
	t.Log("longest seek call:", worst)
	p.close()
	if os.Remove(path) != nil {
		t.Fatal("clip still open")
	}
}

func TestReel(t *testing.T) {
	path := testClip(t, "-f", "lavfi", "-i", "color=red:s=640x360:r=30:d=10", "-f", "lavfi", "-i", "color=blue:s=640x360:r=30:d=10", "-filter_complex", "[0][1]concat", "-c:v", "libx264", "-preset", "ultrafast", "-g", "30")
	command := func(ctx context.Context, args ...string) *exec.Cmd { return exec.CommandContext(ctx, "ffmpeg", args...) }
	for _, length := range []float64{20, 0} {
		r := readReel(thumbnailKey{path: path}, length, command, func() {})
		waitFor(t, "reel", r.whole)
		if len(r.shots) < 19 || r.count != 20 {
			t.Fatal(len(r.shots), r.count)
		}
		p := newPicture(500, 281)
		for at, blue := range map[float64]bool{0: false, 4: false, 12: true, 25: true} {
			r.draw(r.at(at), p)
			q := p.pix[(140*500+250)*4:]
			if blue != (q[0] > 200 && q[2] < 60) || blue == (q[2] > 200 && q[0] < 60) {
				t.Error(at, q[:4])
			}
		}
		r.free()
	}
	var c reels
	for i := 0; i < 5; i++ {
		r := readReel(thumbnailKey{path: path, size: int64(i)}, 20, command, func() {})
		c.add(r)
		if i != 2 { // The third is interrupted, so it is not kept.
			waitFor(t, "reel", r.whole)
		}
	}
	if len(c.list) != reelLimit || c.get(thumbnailKey{path: path, size: 2}) != nil {
		t.Fatal(len(c.list))
	}
	c.abort()
	if os.Remove(path) != nil {
		t.Fatal("clip still open")
	}
}
