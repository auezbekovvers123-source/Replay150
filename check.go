package main

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The recording check saves a short clip of the real game and looks inside it.

const (
	checkGood = iota
	checkNote
	checkBad
)

type checkLine struct {
	Level       int
	Title, Text string
	Fix         string `json:",omitempty"` // Something Studio can change with one click.
}
type checkReport struct {
	Stage    string // waiting, recording, reading, done or failed.
	Done, Of int
	Clip     string
	Lines    []checkLine
}

// checkLoad is what the recorder used while the check ran, in percent. Below zero is unknown.
type checkLoad struct{ CPU, GPU float64 }

type clipFindings struct {
	width, height int
	tracks        int
	shots         int // Pictures that could be decoded.
	black, moving bool
	peaks         []float64 // Loudest moment of each sound track, in dB.
	start, end    float64   // How far sound and picture are apart, in seconds.
	timed         bool
}

var factSize = regexp.MustCompile(`Video:.*?[ ,](\d{2,5})x(\d{2,5})`)
var factPeak = regexp.MustCompile(`max_volume: (-?[\d.]+|-inf) dB`)

// inspect reads a saved clip with FFmpeg. Key frames are enough for the picture.
func inspect(path string, command func(...string) *exec.Cmd) (clipFindings, error) {
	var f clipFindings
	text, _ := command("-nostdin", "-hide_banner", "-i", path).CombinedOutput()
	facts, err := readFacts(string(text))
	if err != nil {
		return f, err
	}
	f.tracks = facts.tracks
	if m := factSize.FindStringSubmatch(string(text)); m != nil {
		f.width, _ = strconv.Atoi(m[1])
		f.height, _ = strconv.Atoi(m[2])
	}
	const size = 64 * 36
	shots, _ := command("-nostdin", "-v", "error", "-threads", "1", "-skip_frame", "nokey", "-i", path, "-map", "0:v:0", "-vf", "scale=64:36", "-fps_mode", "passthrough", "-pix_fmt", "gray", "-f", "rawvideo", "pipe:1").Output()
	f.shots, f.black = len(shots)/size, true
	for i := 0; i < f.shots*size; i++ {
		f.black = f.black && shots[i] <= 24
		if i >= size {
			d := int(shots[i]) - int(shots[i-size])
			f.moving = f.moving || d > 12 || d < -12
		}
	}
	for i := 0; i < f.tracks; i++ {
		text, _ := command("-nostdin", "-hide_banner", "-nostats", "-i", path, "-map", fmt.Sprintf("0:a:%d", i), "-af", "volumedetect", "-f", "null", "-").CombinedOutput()
		peak := -120.0
		if m := factPeak.FindStringSubmatch(string(text)); m != nil && m[1] != "-inf" {
			peak, _ = strconv.ParseFloat(m[1], 64)
		}
		f.peaks = append(f.peaks, peak)
	}
	if f.tracks > 0 {
		list, _ := command("-nostdin", "-v", "error", "-i", path, "-map", "0:v:0", "-map", "0:a:0", "-c", "copy", "-f", "framecrc", "pipe:1").Output()
		f.start, f.end, f.timed = trackGap(string(list))
	}
	return f, nil
}

// trackGap compares where the first two streams of an FFmpeg packet list start and end.
func trackGap(list string) (start, end float64, ok bool) {
	var unit, first, last [2]float64
	var seen [2]bool
	for _, line := range strings.Split(list, "\n") {
		var id int
		var num, den float64
		if n, _ := fmt.Sscanf(line, "#tb %d: %f/%f", &id, &num, &den); n == 3 && id < 2 && den > 0 {
			unit[id] = num / den
			continue
		}
		p := strings.Split(line, ",")
		if len(p) < 5 {
			continue
		}
		id, err := strconv.Atoi(strings.TrimSpace(p[0]))
		pts, e1 := strconv.ParseFloat(strings.TrimSpace(p[2]), 64)
		long, e2 := strconv.ParseFloat(strings.TrimSpace(p[3]), 64)
		if err != nil || e1 != nil || e2 != nil || id < 0 || id > 1 {
			continue
		}
		from, to := pts*unit[id], (pts+long)*unit[id]
		if !seen[id] {
			first[id], last[id], seen[id] = from, to, true
		}
		first[id], last[id] = min(first[id], from), max(last[id], to)
	}
	return first[1] - first[0], last[1] - last[0], seen[0] && seen[1]
}

// judge puts the findings into plain words.
func judge(f clipFindings, c settings, load checkLoad, pace float64, stretched bool) []checkLine {
	var lines []checkLine
	add := func(level int, title, text, fix string) { lines = append(lines, checkLine{level, title, text, fix}) }
	size := fmt.Sprintf("%d x %d", f.width, f.height)
	switch {
	case f.shots == 0:
		add(checkBad, "The picture cannot be read", "The clip has no usable video. Try another encoder, then check again.", encoderFix(c))
	case f.black:
		add(checkBad, "The picture is black", "Set the game to borderless or windowed fullscreen, then check again.", "")
	case !f.moving:
		add(checkNote, "The picture did not move", "Recorded at "+size+", but nothing changed. Check again while you play a match.", "")
	default:
		add(checkGood, "Picture recorded", fmt.Sprintf("%s at %d FPS, from the %s.", size, c.FPS, c.captured()), "")
	}
	if c.Grab == 1 && !c.desk.on {
		add(checkNote, "Whole screen was not used", "The game window was recorded instead. Settings, Recording shows why while the game is open.", "")
	}
	if stretched && c.Shape == 0 && f.shots > 0 {
		add(checkNote, "Your screen is stretched", "The clip is not, so the game looks narrower in it.", "shape")
	}
	const quiet = -60
	switch {
	case c.AudioKbps == 0:
		add(checkNote, "Sound is off", "Clips are saved without sound.", "")
	case f.tracks == 0:
		add(checkBad, "No sound in the clip", "The sound track is missing. Restart PlayItBack and check again.", "")
	case f.peaks[0] < quiet && c.Source == 1:
		add(checkBad, "The sound is silent", "Game-only sound did not work with this game. Record everything you hear instead.", "source")
	case f.peaks[0] < quiet:
		add(checkBad, "The sound is silent", "Make sure the game plays through the default Windows output, then check again.", "")
	default:
		add(checkGood, "Sound recorded", "", "")
	}
	if c.AudioKbps > 0 && c.Mic == 1 && len(f.peaks) > 1 && f.peaks[1] < quiet {
		add(checkNote, "The microphone is silent", "Speak during the check, or pick the right microphone in Windows.", "")
	}
	if f.timed {
		gap := int(max(f.start, -f.start, f.end, -f.end)*1000 + 0.5)
		if gap <= 120 {
			add(checkGood, "Sound and picture line up", fmt.Sprintf("Both tracks start and end within %d ms.", gap), "")
		} else {
			add(checkBad, "Sound and picture drift apart", fmt.Sprintf("The tracks are %d ms apart. Restart PlayItBack and check again.", gap), "")
		}
	}
	if pace > 0 && pace < 0.9 {
		add(checkBad, "Recording is too slow for this PC", fmt.Sprintf("It kept up with %.0f%% of the game. Lower the quality.", pace*100), lighterFix(c))
	}
	switch {
	case load.GPU >= 0:
		// The share of graphics time that FFmpeg used is the best guess without a tool inside the game.
		cost := max(load.GPU, 1)
		text := fmt.Sprintf("Estimate: up to %.0f of every 100 FPS. Recording the %s used %.0f%% of the graphics card and %.1f%% of the processor.", cost, c.captured(), load.GPU, max(load.CPU, 0))
		switch {
		case cost < 6:
			add(checkGood, "Small effect on the game", text, "")
		case cost < 13:
			add(checkNote, "Some effect on the game", text, lighterFix(c))
		default:
			add(checkNote, "Large effect on the game", text, lighterFix(c))
		}
	case load.CPU >= 0:
		add(checkNote, "Effect on the game is unclear", fmt.Sprintf("Recording used %.1f%% of the processor. Windows did not report its graphics use.", load.CPU), "")
	}
	return lines
}

// captured names the capture method that made a clip, so two checks can be compared.
func (c settings) captured() string {
	if c.desk.on {
		return "whole screen"
	}
	return "game window"
}
func encoderFix(c settings) string {
	if c.Encoder != automatic {
		return "encoder"
	}
	return ""
}
func lighterFix(c settings) string {
	if p := qualityPresets[0].values; c.Height != p[0] || c.FPS != p[1] || c.Mbps != p[2] {
		return "lighter"
	}
	return ""
}

// explain says why no clip was recorded at all.
func explain(label, why string, c settings) checkLine {
	switch {
	case strings.Contains(label, "No frames") || strings.Contains(why, "no video frames"):
		return checkLine{checkBad, "The game gave no picture", "Set the game to borderless or windowed fullscreen, then check again.", ""}
	case strings.Contains(label, "Dark or unreadable") || strings.Contains(why, "no readable picture"):
		return checkLine{checkBad, "The picture was black", "Set the game to borderless or windowed fullscreen, then check again.", ""}
	case why != "":
		text := "Windows or the graphics driver stopped the recording: " + why + "."
		if encoderFix(c) == "" {
			text += " Update the graphics driver, then check again."
		}
		return checkLine{checkBad, "Recording could not start", text, encoderFix(c)}
	}
	return checkLine{checkBad, "No game was recorded", "Open a game you added within 3 minutes and stay in it until you hear the sound.", ""}
}

// headline sums up a finished check.
func (r *checkReport) headline() string {
	worst := checkGood
	for _, l := range r.Lines {
		worst = max(worst, l.Level)
	}
	return []string{"Everything works", "It works, with a note", "Something needs fixing"}[worst]
}

const testSeconds = 20

type clipTest struct {
	deadline time.Time
	history  *ring
	start    int64
	began    time.Time
	length   int // Seconds to record. Less when the replay itself is shorter.
	load     func() checkLoad
}

func (t *clipTest) progress(r *ring) int {
	_, _, n, _ := r.stats()
	if t.history == nil {
		t.history, t.start, t.began = r, n, time.Now()
	}
	if r != t.history {
		return -1
	}
	return int(n - t.start)
}

// pace compares recorded seconds with real ones. 1 means it keeps up.
func (t *clipTest) pace(r *ring) float64 {
	passed := time.Since(t.began).Seconds()
	if passed < 5 {
		return 0
	}
	return float64(t.progress(r)+1) / passed // The newest second is still being written.
}
