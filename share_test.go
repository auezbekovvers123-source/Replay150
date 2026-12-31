package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func shareCommand(ctx context.Context, a ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "ffmpeg", a...)
}

// noisy makes a clip that is hard to compress, with a second track for the microphone.
func noisy(t *testing.T, seconds, codec string, more ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "2026-12-29 10-00-00.000.mp4")
	a := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=60,noise=alls=40:allf=t", "-f", "lavfi", "-i", "sine=f=300", "-f", "lavfi", "-i", "sine=f=900",
		"-t", seconds, "-map", "0", "-map", "1", "-map", "2", "-c:v", codec, "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-g", "60", "-c:a", "aac"}
	if out, err := exec.Command("ffmpeg", append(append(a, more...), path)...).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	return path
}
func factsOf(t *testing.T, path string) (clipFacts, string) {
	t.Helper()
	text, _ := shareCommand(context.Background(), "-hide_banner", "-i", path).CombinedOutput()
	f, err := readFacts(string(text))
	if err != nil {
		t.Fatal(string(text))
	}
	return f, string(text)
}

func TestShareMakesBigClipsFit(t *testing.T) {
	path := noisy(t, "12", "libx264", "-b:v", "30M", "-minrate", "30M", "-maxrate", "30M", "-bufsize", "30M")
	before, _ := os.ReadFile(path)
	if len(before) < shareLimit {
		t.Fatal("the test clip is too small", len(before))
	}
	dir, last := t.TempDir(), float32(0)
	stale := filepath.Join(dir, "clip-old")
	os.Mkdir(stale, 0700)
	os.Chtimes(stale, time.Now(), time.Now().Add(-25*time.Hour))
	out, err := shareClip(context.Background(), path, dir, shareName("Ace: 1/5"), 0, 0, shareCommand, func(p float32) { last = p })
	if err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(out)
	f, text := factsOf(t, out)
	if info.Size() >= shareLimit || info.Size() < shareLimit/3 || f.seconds < 11.8 || f.seconds > 12.3 || f.tracks != 1 || !strings.Contains(text, "h264") || last < 0.9 {
		t.Fatal(info.Size(), f, last, text)
	}
	if filepath.Base(out) != "PlayItBack Ace 15.mp4" {
		t.Fatal(out)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("the clip was changed")
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("old copies stay")
	}
}

func TestShareKeepsSmallClipsAndCutsParts(t *testing.T) {
	path := noisy(t, "4", "libx264", "-b:v", "4M")
	out, err := shareClip(context.Background(), path, t.TempDir(), "a.mp4", 0, 0, shareCommand, func(float32) {})
	if err != nil {
		t.Fatal(err)
	}
	if f, text := factsOf(t, out); f.tracks != 1 || f.fps != 60 || !strings.Contains(text, "1280x720") {
		t.Fatal(text)
	}
	if out, err = shareClip(context.Background(), path, t.TempDir(), "a.mp4", 1.25, 2.75, shareCommand, func(float32) {}); err != nil {
		t.Fatal(err)
	}
	if f, _ := factsOf(t, out); f.seconds < 1.4 || f.seconds > 1.65 {
		t.Fatal("the part is not exact", f.seconds)
	}
	hevc := noisy(t, "1", "libx265", "-b:v", "2M")
	if out, err = shareClip(context.Background(), hevc, t.TempDir(), "a.mp4", 0, 0, shareCommand, func(float32) {}); err != nil {
		t.Fatal(err)
	}
	if _, text := factsOf(t, out); !strings.Contains(text, "Video: h264") {
		t.Fatal("HEVC does not play in every chat")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	dir := t.TempDir()
	if _, err := shareClip(ctx, path, dir, "a.mp4", 0, 0, shareCommand, func(float32) {}); err != context.Canceled {
		t.Fatal(err)
	}
	if _, err := shareClip(context.Background(), path+"x", dir, "a.mp4", 0, 0, shareCommand, func(float32) {}); err == nil {
		t.Fatal("missing clip")
	}
}

func TestSharePlanFits(t *testing.T) {
	for _, length := range []float64{1, 15, 30, 60, 150, 300} {
		p := planShare(400e6, length, length, 60, true)
		if p.kbps < 300 || float64(p.kbps+p.sound)*1000/8*length > shareAim {
			t.Fatal(length, p)
		}
	}
	for in, want := range map[string]string{"": "PlayItBack Replay.mp4", " ..": "PlayItBack Replay.mp4", `a\b:"c"`: "PlayItBack abc.mp4", strings.Repeat("ž", 90): "PlayItBack " + strings.Repeat("ž", 60) + ".mp4"} {
		if got := shareName(in); got != want {
			t.Fatal(got)
		}
	}
}

func TestWatchCopyForDiscord(t *testing.T) {
	shareDir = t.TempDir()
	b := newBench(t, 1040, 700, 1, withClips(t))
	b.key('C') // Without a clip and without Ctrl nothing happens.
	c := b.clips.all[0]
	b.click("home/latest")
	b.wait("playing", func() bool { return b.player.ready() })
	b.click("player/more")
	b.shot("share-menu")
	b.key(keyEscape)
	b.click("player/copy")
	b.wait("copy", func() bool { return b.sharing == nil })
	if !strings.HasPrefix(b.h.file, shareDir) || b.toast == nil || !strings.Contains(b.toast.text, "Ctrl+V") {
		t.Fatal(b.h.file, b.toast)
	}
	b.shot("share-done")
	whole := b.h.file
	b.click("player/trim")
	b.wait("film strip", func() bool { return b.player.strip[stripFrames-1] != nil })
	b.player.end = 1.5
	b.settle()
	b.shot("share-trim")
	b.click("trim/copy")
	b.wait("part", func() bool { return b.sharing == nil })
	if f, _ := factsOf(t, b.h.file); b.h.file == whole || f.seconds > 1.8 || !b.player.cut {
		t.Fatal("trimmed copy", f, b.h.file)
	}
	b.keyDown('C', true, false)
	b.wait("shortcut", func() bool { return b.sharing == nil })
	// A slow copy shows its progress and can be stopped.
	b.h.slow = true
	b.keyDown('C', true, false)
	b.h.file = ""
	b.wait("sheet", func() bool { return b.sheet != nil && b.sheet.open })
	b.sharing.part = 0.42
	b.settle()
	b.shot("share-busy")
	b.click("sheet/cancel")
	b.wait("stopped", func() bool { return b.sharing == nil })
	if b.h.file != "" || b.sheet != nil && b.sheet.open {
		t.Fatal("cancel still copied")
	}
	b.copyOriginal(c)
	if filepath.Base(b.h.file) != c.name {
		t.Fatal(b.h.file)
	}
}
