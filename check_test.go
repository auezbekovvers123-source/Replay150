package main

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

func levels(lines []checkLine) string {
	s := ""
	for _, l := range lines {
		s += string("+~!"[l.Level])
	}
	return s
}

func TestRecordingCheckFindsProblems(t *testing.T) {
	ff := func(args ...string) *exec.Cmd { return exec.Command("ffmpeg", args...) }
	video := []string{"-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-c:a", "aac"}
	c := defaults
	idle := checkLoad{1, 2}
	for _, x := range []struct {
		name, picture, sound string
		mic                  bool
		want                 string
	}{
		{"good", "testsrc2=s=640x360:r=30:d=5", "sine=d=5", false, "++++"},
		{"black", "color=black:s=640x360:r=30:d=5", "sine=d=5", false, "!+++"},
		{"frozen", "color=red:s=640x360:r=30:d=5", "sine=d=5", false, "~+++"},
		{"silent", "testsrc2=s=640x360:r=30:d=5", "anullsrc=d=5", false, "+!++"},
		{"short sound", "testsrc2=s=640x360:r=30:d=5", "sine=d=4", false, "++!+"},
		{"silent microphone", "testsrc2=s=640x360:r=30:d=5", "sine=d=5", true, "++~++"},
	} {
		args := []string{"-f", "lavfi", "-i", x.picture, "-f", "lavfi", "-i", x.sound}
		if x.mic {
			args = append(args, "-f", "lavfi", "-i", "anullsrc=d=5", "-map", "0", "-map", "1", "-map", "2")
		}
		f, err := inspect(testClip(t, append(args, video...)...), ff)
		if err != nil || f.width != 640 || f.height != 360 {
			t.Fatal(x.name, f, err)
		}
		c.Mic = int(on(x.mic))
		if got := levels(judge(f, c, idle, 1, false)); got != x.want {
			t.Errorf("%s: %s, want %s, %+v", x.name, got, x.want, f)
		}
	}
	good := clipFindings{width: 640, height: 360, tracks: 1, shots: 5, moving: true, peaks: []float64{-9}, timed: true}
	c = defaults
	c.Height, c.Shape = 1080, 0
	lines := judge(good, c, checkLoad{3, 20}, 0.6, true)
	if levels(lines) != "+~++!~" || lines[1].Fix != "shape" || lines[4].Fix != "lighter" {
		t.Error(lines)
	}
	if (&checkReport{Lines: lines}).headline() != "Something needs fixing" {
		t.Error("headline")
	}
	for _, l := range judge(good, c, checkLoad{-1, -1}, 1, false) {
		if strings.Contains(l.Title, "effect") {
			t.Error("a cost without a measurement", l)
		}
	}
	for _, l := range lines {
		if _, ok := repairs[l.Fix]; l.Fix != "" && !ok {
			t.Error("no repair for", l.Fix)
		}
	}
	if l := explain("Capture stopped | x", "FFmpeg ended: exit status 5", c); l.Fix != "encoder" || !strings.Contains(l.Text, "exit status 5") {
		t.Error(l)
	}
	if l := explain("No frames | try borderless window", "", c); !strings.Contains(l.Text, "borderless") {
		t.Error(l)
	}
}

func TestCheckNamesCapture(t *testing.T) {
	good := clipFindings{width: 1280, height: 720, shots: 5, moving: true}
	c := defaults
	c.AudioKbps, c.Grab = 0, 1
	text := func() string { return fmt.Sprint(judge(good, c, checkLoad{1, 3}, 1, false)) }
	if got := text(); !strings.Contains(got, "from the game window") || !strings.Contains(got, "Whole screen was not used") {
		t.Fatal(got)
	}
	c.desk.on = true
	if got := text(); !strings.Contains(got, "from the whole screen") || !strings.Contains(got, "Recording the whole screen used 3%") || strings.Contains(got, "not used") {
		t.Fatal(got)
	}
}
