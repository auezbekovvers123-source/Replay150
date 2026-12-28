package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClipIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clips.json")
	name := "2026-12-28 10-00-00.000.mp4"
	x := &clipIndex{path: path}
	if err := x.update(name, func(c *clipInfo) { c.Game, c.Seconds = "VALORANT", 150 }); err != nil {
		t.Fatal(err)
	}
	if err := x.update(name, func(c *clipInfo) { c.Title, c.Favorite = "Ace", true }); err != nil {
		t.Fatal(err)
	}
	y := &clipIndex{path: path}
	got := y.all()[name]
	if got != (clipInfo{"VALORANT", "Ace", 150, true}) || !y.protected(name) || y.protected("other") {
		t.Fatal(got)
	}
	trim := clipDetails(y.all(), "2026-12-28 10-00-00.000-trim-12-trim-13.mp4")
	if trim != (clipInfo{Game: "VALORANT", Title: "Ace"}) {
		t.Fatal("trim details", trim)
	}
	if !clipMatches(got, favoriteClips) || clipMatches(trim, favoriteClips) || !clipMatches(trim, "VALORANT") || clipMatches(trim, "CS") || !clipMatches(trim, allClips) {
		t.Fatal("filter")
	}
	// A damaged file must neither be overwritten nor release favorites to cleanup.
	if err := os.WriteFile(path, []byte("{bad"), 0600); err != nil {
		t.Fatal(err)
	}
	z := &clipIndex{path: path}
	if z.update(name, func(c *clipInfo) { c.Title = "x" }) == nil || !z.protected("anything") {
		t.Fatal("damaged index")
	}
	if b, _ := os.ReadFile(path); string(b) != "{bad" {
		t.Fatal("overwrote damaged index")
	}
	bad := &clipIndex{path: filepath.Join(path, "missing", "clips.json"), clips: map[string]clipInfo{}, loaded: true}
	if bad.update(name, func(c *clipInfo) { c.Favorite = true }) == nil || bad.protected(name) {
		t.Fatal("failed write kept in memory")
	}
}
func TestGameLabel(t *testing.T) {
	for path, want := range map[string]string{
		`c:\riot\valorant-win64-shipping.exe`: "VALORANT",
		`d:\games\cs2.exe`:                    "Counter-Strike 2",
		`d:\games\my_indie-game.exe`:          "My Indie Game",
		`game.exe`:                            "Game",
		"":                                    "",
	} {
		if got := gameLabel(path); got != want {
			t.Fatal(path, got)
		}
	}
	if cleanTitle("  a\nb  ") != "a b" || len([]rune(cleanTitle(string(make([]rune, 200))+"é"))) > 80 {
		t.Fatal("title")
	}
}
func TestHealthSchedule(t *testing.T) {
	if healthDelay(0) != 25*time.Second || healthDelay(1) != 50*time.Second || healthDelay(99) != healthMaximum {
		t.Fatal("delay")
	}
	fill := func(sizes ...int) *ring {
		r := &ring{}
		for _, n := range sizes {
			r.chunks = append(r.chunks, make([]byte, n))
			r.size += n
		}
		return r
	}
	steady := []int{100, 90, 110, 100, 95, 100, 105, 100}
	if fill(steady...).sizeDropped() || fill(append(steady, 90, 80, 70, 60)...).sizeDropped() {
		t.Fatal("false alarm")
	}
	if !fill(append(steady, 10, 9, 8, 9)...).sizeDropped() {
		t.Fatal("missed freeze")
	}
}
func TestCleanupKeepsFavorites(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(dir, "index.json")
	names := []string{"2026-01-01 00-00-00.001.mp4", "2026-01-01 00-00-00.002.mp4", "2026-01-01 00-00-00.003.mp4"}
	favorite := names[0]
	protected := func(n string) bool { return n == favorite }
	for i, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("12345"), 0600); err != nil {
			t.Fatal(err)
		}
		limit := int64(100)
		if i == 2 {
			limit = 5
		}
		if _, err := maintainClips(index, dir, name, limit, func() bool { return true }, protected); err != nil {
			t.Fatal(err)
		}
	}
	if !present(filepath.Join(dir, names[0])) || present(filepath.Join(dir, names[1])) || !present(filepath.Join(dir, names[2])) {
		t.Fatal("favorite cleanup")
	}
	favorite = ""
	if n, err := maintainClips(index, dir, names[2], 5, func() bool { return true }, protected); n != 1 || err != nil || present(filepath.Join(dir, names[0])) {
		t.Fatal("unfavorited clip left unmanaged", n, err)
	}
}
func TestTone(t *testing.T) {
	tones := map[string][]byte{"added": addedTone(), "removed": removedTone(), "failed": failedTone()}
	for i := 1; i < len(soundNames); i++ {
		tones[soundNames[i]] = savedTone(i)
	}
	if len(makeSaved) != len(soundNames) {
		t.Fatal("every sound needs a name")
	}
	for name, b := range tones {
		path := filepath.Join(t.TempDir(), "tone.wav")
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := ff("-v", "error", "-xerror", "-i", path, "-f", "null", "-").CombinedOutput(); err != nil || len(out) != 0 {
			t.Fatal(name, string(out), err)
		}
		// Quiet enough for a game, short, and no click at either end.
		peak, last := 0, 0
		for i := 44; i+1 < len(b); i += 2 {
			last = int(int16(uint16(b[i]) | uint16(b[i+1])<<8))
			peak = max(peak, last, -last)
		}
		first := int(int16(uint16(b[44]) | uint16(b[45])<<8))
		if peak > 12000 || peak < 6000 || len(b) > 44+toneRate*4*12/10 || first*first > 10000 || last*last > 10000 {
			t.Fatal(name, peak, len(b), first, last)
		}
	}
}
func TestPickable(t *testing.T) {
	for path, want := range map[string]bool{
		`c:\riot\valorant-win64-shipping.exe`: true,
		`c:\apps\chrome.exe`:                  false,
		`c:\apps\discord.exe`:                 false,
		`c:\windows\explorer.exe`:             false,
		"":                                    false,
	} {
		if pickable(path) != want {
			t.Fatal(path)
		}
	}
}
func TestSaveSoundUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for body, want := range map[string]int{`{"FPS":60}`: 1, `{"FPS":60,"SaveSound":0}`: 0, `{"FPS":60,"SaveSound":4}`: 4} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if c := loadSettings(path); c.SaveSound != want || c.FPS != 60 {
			t.Fatal(body, c.SaveSound)
		}
	}
}
