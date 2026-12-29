package main

import "testing"

func TestFriendlyStatus(t *testing.T) {
	for in, want := range map[string]string{
		"": "Starting recorder…",
		"Game + audio | 720p 60 FPS | NVIDIA NVENC | 96 s, 52 MB":                                   "Recording game and sound",
		"Game only | 720p 60 FPS | NVIDIA NVENC | Adaptive 30/60 FPS | Battery saver | 96 s, 52 MB": "Recording game  ·  Adaptive 30/60 FPS  ·  Battery saver",
		"Game unfocused | 96 s ready to save":                                                       "Game in the background. 96 s ready to save",
		"No frames | try borderless window":                                                         "No frames. Try borderless window",
		"Paused":                                                                                    "Paused",
	} {
		if got := statusLine(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := saveLine("Saved 2026-12-23 18-43-07.123.mp4 in 412 ms"); got != "Saved 23 Dec at 18:43 in 0.4 s" {
		t.Error(got)
	}
	if got := saveLine("Saved 2026-12-23 18-43-07.123 test.mp4 in 1412 ms"); got != "Test clip saved 23 Dec at 18:43 in 1.4 s" {
		t.Error(got)
	}
	if got := saveLine("Save failed. Disk full"); got != "Save failed. Disk full" {
		t.Error(got)
	}
}

func TestWindowFitsSmallScreens(t *testing.T) {
	for _, c := range [][4]int{{96, 1920, 1040, 96}, {120, 1366, 728, 110}, {144, 1920, 1040, 144}, {192, 1920, 1040, 160}} {
		if got := fitScale(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %d", c, got)
		}
	}
}
