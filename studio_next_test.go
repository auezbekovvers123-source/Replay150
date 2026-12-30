package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestProfiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profiles.json")
	game := "game.exe"
	c := defaults
	c.Encoder = automatic
	c.Mic = 1
	c.Folder = "private"
	c.StorageGB = 10
	p := videoProfile{0: {true, 0}, 1: {true, 60}, 3: {true, 0}}
	original := profileMap{}
	m, err := original.change(path, game, videoProfile{}, p)
	if err != nil || len(original) != 0 {
		t.Fatal(err, original)
	}
	m = readProfiles(path, map[string]bool{game: true})
	want := c
	want.Height, want.FPS, want.Encoder = 0, 60, 0
	if m.effective(game, c) != want || m.effective("other.exe", c) != c {
		t.Fatal("inheritance")
	}
	c.Mbps = 12
	if m.effective(game, c).Mbps != 12 {
		t.Fatal("global edits lost")
	}
	if _, err = m.change(path, game, videoProfile{}, videoProfile{}); err == nil {
		t.Fatal("stale write")
	}
	if _, err = m.change(path, game, p, videoProfile{1: {true, 999}}); err == nil {
		t.Fatal("invalid fps")
	}
	if _, err = m.change(filepath.Join(dir, "missing", "file"), game, p, videoProfile{}); err == nil || m[game] != p {
		t.Fatal("failed write")
	}
	if len(readProfiles(path, map[string]bool{})) != 0 {
		t.Fatal("forgotten game")
	}
	m, err = m.change(path, game, p, videoProfile{})
	if err != nil || m.effective(game, c) != c {
		t.Fatal("reset")
	}
	if err = os.WriteFile(path, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if len(readProfiles(path, map[string]bool{game: true})) != 0 {
		t.Fatal("malformed file")
	}
}
func TestThumbnailCache(t *testing.T) {
	var c thumbCache
	for i := 0; i < thumbLimit; i++ {
		c.add(thumbnail{key: thumbnailKey{size: int64(i)}})
	}
	if _, ok := c.get(thumbnailKey{size: 0}); !ok {
		t.Fatal("miss")
	}
	c.add(thumbnail{key: thumbnailKey{size: 400}})
	if _, ok := c.get(thumbnailKey{size: 1}); ok || len(c) != thumbLimit {
		t.Fatal("eviction")
	}
	if _, ok := c.get(thumbnailKey{size: 0, modified: 99}); ok {
		t.Fatal("stale hit")
	}
}
func TestThumbnailDecode(t *testing.T) {
	dir := t.TempDir()
	name := "2026-12-28 10-10-10.123 test.mp4"
	path := filepath.Join(dir, name)
	if _, err := thumbKey(dir, "../"+name); err == nil {
		t.Fatal("traversal")
	}
	if out, err := ff("-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=10:d=1", "-threads", "1", "-c:v", "libx264", path).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
	key, err := thumbKey(dir, name)
	if err != nil {
		t.Fatal(err)
	}
	cmd := func(ctx context.Context, args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "ffmpeg", args...)
	}
	if len(decodeThumb(context.Background(), key, cmd).pixels) != thumbBytes {
		t.Fatal("preview failed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(decodeThumb(ctx, key, cmd).pixels) != 0 {
		t.Fatal("cancel")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal("handle held", err)
	}
	if len(decodeThumb(context.Background(), key, cmd).pixels) != 0 {
		t.Fatal("missing file")
	}
}

func TestOlderGameSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	os.WriteFile(path, []byte(`{"c:\\\\a.exe":[{"Set":false,"Value":0},{"Set":true,"Value":60},{},{},{},{}]}`), 0600)
	game := `c:\\a.exe`
	m := readProfiles(path, map[string]bool{game: true})
	if c := m.effective(game, defaults); c.FPS != 60 || c.Grab != 0 {
		t.Fatal(m, c)
	}
	p := m[game]
	p[6] = override{true, 1}
	if m, err := m.change(path, game, m[game], p); err != nil || m.effective(game, defaults).Grab != 1 || m.effective("other", defaults).Grab != 0 {
		t.Fatal(m, err)
	}
}
