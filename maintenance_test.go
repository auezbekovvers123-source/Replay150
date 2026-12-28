package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStorageOwnership(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(dir, "managed.json")
	create := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("abcd"), 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	keep := create("2026-01-01 01-01-01.000.mp4")
	old := create("2026-01-01 01-01-01.001.mp4")
	edited := create("2026-01-01 01-01-01.002.mp4")
	latest := create("2026-01-01 01-01-01.003 test.mp4")
	run := func(name string, limit int64, on bool, want int) {
		n, err := maintainClips(index, dir, name, limit, func() bool { return on }, func(string) bool { return false })
		if err != nil || n != want {
			t.Fatalf("%s removed %d, error %v", name, n, err)
		}
	}
	run(keep, 0, true, 0)
	run(old, 20, true, 0)
	run(edited, 20, true, 0)
	if err := os.WriteFile(filepath.Join(dir, edited), []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	run(latest, 1, false, 0)
	run(latest, 1, true, 1)
	for _, name := range []string{keep, edited, latest} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, old)); !os.IsNotExist(err) {
		t.Fatal("old managed clip retained")
	}
	for _, name := range []string{"../" + keep, "unrelated.mp4", create("2026-01-01 01-01-01.000-trim-7.mp4")} {
		if _, ok := managedFile(dir, name); ok {
			t.Fatal("accepted", name)
		}
	}
}

func TestMaintenanceDefaults(t *testing.T) {
	c := defaults
	if c.BatterySaver || c.StorageGB != 0 {
		t.Fatal("expected opt-in")
	}
	for _, limit := range storageLimits {
		c.StorageGB = limit
		if !c.valid() {
			t.Fatal(limit)
		}
	}
	c.StorageGB = 2
	if c.valid() {
		t.Fatal("unrecognized limit")
	}
	c.StorageGB = 10
	c.BatterySaver = true
	if c.recording() != defaults.recording() {
		t.Fatal("unnecessary buffer reset")
	}
	if batteryFPS(60, false, true) != 60 || batteryFPS(60, true, false) != 60 || batteryFPS(45, true, true) != 30 || batteryFPS(24, true, true) != 24 {
		t.Fatal("battery policy")
	}
	c.Folder = "sensitive-folder"
	data, err := diagnostics(c, "AMF", 30, 12, 0, false, true, []string{"audio restored"})
	if err != nil || bytes.Contains(data, []byte(c.Folder)) || !bytes.Contains(data, []byte("audio restored")) {
		t.Fatal("report")
	}
}

func TestSegmentReader(t *testing.T) {
	chunks := [][]byte{[]byte("abc"), nil, []byte("def")}
	s := segmentStream{chunks: chunks}
	first := make([]byte, 2)
	if _, err := io.ReadFull(&s, first); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if n, err := s.WriteTo(&out); n != 4 || err != nil || out.String() != "cdef" || string(chunks[0]) != "abc" {
		t.Fatal(n, err, out.String())
	}
}

func TestCleanupSkipsLockedClip(t *testing.T) {
	dir := t.TempDir()
	index := filepath.Join(dir, "index.json")
	names := []string{"2026-01-01 00-00-00.001.mp4", "2026-01-01 00-00-00.002.mp4", "2026-01-01 00-00-00.003.mp4"}
	save := func(name string, limit int64) (int, error) {
		return maintainClips(index, dir, name, limit, func() bool { return true }, func(string) bool { return false })
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("12345"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range names[:2] {
		if _, err := save(name, 100); err != nil {
			t.Fatal(err)
		}
	}
	defer func() { removeClip = os.Remove }()
	removeClip = func(path string) error {
		if filepath.Base(path) == names[0] {
			return os.ErrPermission
		}
		return os.Remove(path)
	}
	if n, err := save(names[2], 5); n != 1 || err == nil || !present(filepath.Join(dir, names[0])) || present(filepath.Join(dir, names[1])) {
		t.Fatal("locked clip handling", n, err)
	}
	removeClip = os.Remove
	if n, err := save(names[2], 5); n != 1 || err != nil || present(filepath.Join(dir, names[0])) {
		t.Fatal("locked clip was forgotten", n, err)
	}
}

func present(path string) bool { _, err := os.Stat(path); return err == nil }
