package main

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeHost plays Windows and the recorder.
type fakeHost struct {
	mu       sync.Mutex
	state    panelState
	details  map[string]clipInfo
	asked    []panelRequest
	queue    chan func()
	deleted  []string
	commands []string
	clip     string
	file     string
	slow     bool // FFmpeg never ends.
	bright   bool
}

func (h *fakeHost) call(q panelRequest) panelState {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &h.state
	s.Error, s.Clips = "", nil
	if q.Action != "" && q.Action != "clips" {
		h.asked = append(h.asked, q)
	}
	switch q.Action {
	case "apply":
		if err := q.apply(s.Config, func(c settings) error { s.Config, s.Effective = c, c; return nil }); err != nil {
			s.Error = err.Error()
		}
	case "add":
		s.Games = append(append([]string{}, s.Games...), q.Name)
	case "remove":
		s.Games = nil
	case "pause":
		s.Paused = !s.Paused
	case "startup":
		s.Startup = !s.Startup
	case "profile":
		s.Profiles = profileMap{q.Name: q.ProfileNext}
	case "test":
		s.Check = &checkReport{Stage: "waiting", Of: 20}
	case "cancelTest":
		s.Check = nil
	case "update":
		s.Update = updateState{Stage: "checking", Asked: true}
	case "updateSeen":
		s.Update.Asked = false
	case "download":
		s.Update.Stage, s.Update.Total = "downloading", 80e6
	case "stopDownload":
		s.Update.Stage = "available"
	case "save":
		s.Last = "Saved 2026-12-29 10-00-00.000.mp4 in 380 ms"
	case "clip":
		h.details[q.Name] = q.Clip
	case "clips":
		s.Clips = map[string]clipInfo{}
		for k, v := range h.details {
			s.Clips[k] = v
		}
	}
	return *s
}
func (h *fakeHost) post(f func())                     { h.queue <- f }
func (h *fakeHost) after(d time.Duration, f func())   { time.AfterFunc(d, func() { h.queue <- f }) }
func (h *fakeHost) open(string) bool                  { return true }
func (h *fakeHost) show(string)                       {}
func (h *fakeHost) recycle(p string) error            { h.deleted = append(h.deleted, p); return os.Remove(p) }
func (h *fakeHost) folder(string) string              { return "" }
func (h *fakeHost) appIcon(string) *picture           { return nil }
func (h *fakeHost) usage(panelState) (string, string) { return "1.2%", "184 MB" }
func (h *fakeHost) copyText(s string)                 { h.clip = s }
func (h *fakeHost) copyFile(p string) bool            { h.file = p; return true }
func (h *fakeHost) pasteText() string                 { return h.clip }
func (h *fakeHost) window(c string)                   { h.commands = append(h.commands, c) }
func (h *fakeHost) speaker() (speaker, error)         { return nil, fmt.Errorf("no sound device") }
func (h *fakeHost) light() bool                       { return h.bright }
func (h *fakeHost) sound([]byte)                      {}
func (h *fakeHost) running([]string) []string {
	return []string{`c:\games\cs2\cs2.exe`, `c:\riot games\valorant-win64-shipping.exe`}
}
func (h *fakeHost) command(ctx context.Context, args ...string) *exec.Cmd {
	if h.slow {
		return exec.CommandContext(ctx, "sleep", "60")
	}
	return exec.CommandContext(ctx, "ffmpeg", args...)
}

type bench struct {
	*app
	t    *testing.T
	h    *fakeHost
	c    canvas
	w, d float32
}

func newBench(t *testing.T, w, h int, scale float32, change func(*fakeHost)) *bench {
	c := defaults
	c.FPS = 60
	x := &fakeHost{queue: make(chan func(), 1000), details: map[string]clipInfo{}}
	x.state = panelState{Config: c, Effective: c, EffectiveFPS: 60, Status: "Game unfocused | 96 s ready to save", Last: "Saved 2026-12-28 18-43-07.123.mp4 in 412 ms",
		Game: `c:\riot games\valorant-win64-shipping.exe`, Games: []string{`c:\riot games\valorant-win64-shipping.exe`, `d:\games\cs2\cs2.exe`}, Seconds: 96, Bytes: 52000000, Encoder: "NVIDIA NVENC", Folder: t.TempDir(), Profiles: profileMap{`d:\games\cs2\cs2.exe`: {1: {true, 60}}}}
	if change != nil {
		change(x)
	}
	b := &bench{app: newApp(x, scale), t: t, h: x, w: float32(w), d: float32(h)}
	b.c.picture = newPicture(int(float32(w)*scale), int(float32(h)*scale))
	b.settle()
	return b
}

// settle runs frames until nothing moves.
func (b *bench) settle() {
	for i := 0; i < 400; i++ {
		b.drain()
		b.ui.advance(1.0 / 60)
		busy := b.frame(b.w, b.d)
		b.c.draw(b.ui.ops)
		if !busy {
			return
		}
	}
	b.t.Fatal("never settles")
}
func (b *bench) drain() {
	for {
		select {
		case f := <-b.h.queue:
			f()
		default:
			return
		}
	}
}
func (b *bench) wait(what string, ok func() bool) {
	b.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		b.settle()
		if ok() {
			return
		}
	}
	b.t.Fatal("timed out: " + what)
}
func (b *bench) at(id string) (float32, float32) {
	b.t.Helper()
	r := b.ui.find(id)
	if r == nil {
		var ids []string
		for _, r := range b.ui.regions {
			ids = append(ids, r.id)
		}
		b.t.Fatalf("no %q in %v", id, ids)
	}
	return r.at.x + r.at.w/2, r.at.y + r.at.h/2
}
func (b *bench) click(id string) {
	b.t.Helper()
	x, y := b.at(id)
	b.ui.move(x, y)
	b.settle()
	b.ui.down(x, y)
	b.settle()
	b.ui.up(x, y)
	b.settle()
}
func (b *bench) key(k int) { b.keyDown(k, false, false); b.settle() }
func (b *bench) last() panelRequest {
	if len(b.h.asked) == 0 {
		return panelRequest{}
	}
	return b.h.asked[len(b.h.asked)-1]
}

// shot saves a screen when SHOTS names a folder.
func (b *bench) shot(name string) {
	dir := os.Getenv("SHOTS")
	if dir == "" {
		return
	}
	m := image.NewRGBA(image.Rect(0, 0, b.c.w, b.c.h))
	for i := 0; i < len(b.c.pix); i += 4 {
		m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = b.c.pix[i+2], b.c.pix[i+1], b.c.pix[i], 255
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		b.t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, m)
}

func makeClip(t *testing.T, path, source string, seconds int, extra ...string) {
	args := []string{"-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("%s=s=640x360:r=30", source)}
	args = append(append(args, extra...), "-t", fmt.Sprint(seconds), "-c:v", "libx264", "-preset", "ultrafast", "-g", "30", "-pix_fmt", "yuv420p", "-c:a", "aac", path)
	if out, err := exec.Command("ffmpeg", args...).CombinedOutput(); err != nil {
		t.Fatal(string(out), err)
	}
}
func withClips(t *testing.T) func(*fakeHost) {
	return func(h *fakeHost) {
		now := time.Now()
		sources := []string{"testsrc2", "mandelbrot", "smptehdbars", "testsrc", "pal75bars"}
		games := []string{"VALORANT", "Counter-Strike 2", "VALORANT", "VALORANT", "Counter-Strike 2"}
		titles := []string{"Ace on Ascent", "", "Clutch 1v3 with the last bullet, a very long title", "", "Knife round"}
		for i := range sources {
			at := now.Add(-time.Duration([]int{1, 2, 26, 27, 80}[i]) * time.Hour)
			name := at.Format("2006-01-02 15-04-05") + ".000.mp4"
			if i < 2 {
				makeClip(t, filepath.Join(h.state.Folder, name), sources[i], 4, "-f", "lavfi", "-i", "sine=d=4", "-f", "lavfi", "-i", "sine=f=880:d=4", "-map", "0", "-map", "1", "-map", "2")
			} else {
				makeClip(t, filepath.Join(h.state.Folder, name), sources[i], 2)
			}
			h.details[name] = clipInfo{Game: games[i], Title: titles[i], Seconds: []int{150, 150, 42, 150, 30}[i], Favorite: i == 0 || i == 2}
		}
	}
}

func TestScreens(t *testing.T) {
	b := newBench(t, 1040, 700, 1.5, withClips(t))
	b.wait("previews", func() bool { return len(b.clips.cache) == 1 })
	b.shot("home")
	b.click("side/Clips")
	b.wait("previews", func() bool { return len(b.clips.cache) == 5 })
	b.ui.leave()
	b.settle()
	b.shot("clips")
	b.click("clips/filter")
	b.shot("menu")
	b.key(keyEscape)
	b.click("side/Games")
	b.shot("games")
	b.click(`game/d:\games\cs2\cs2.exe`)
	b.shot("game")
	b.click("game/remove")
	b.shot("sheet")
	b.key(keyEscape)
	b.click("side/Settings")
	for i, name := range parts {
		b.click("part/" + name)
		b.shot(fmt.Sprintf("settings%d", i))
	}
	b.click("part/Recording")
	b.click("set/Frame rate")
	b.shot("popup")
}

func TestWatchTrimRenameDelete(t *testing.T) {
	b := newBench(t, 1040, 700, 1, withClips(t))
	first := b.clips.all[0].name
	b.click("home/latest")
	b.wait("playing", func() bool { return b.player.ready() && b.player.gen > 5 })
	b.ui.leave()
	b.settle()
	b.shot("player")
	b.key(keySpace)
	if _, paused, _, _ := b.player.status(); !paused {
		t.Fatal("Space does not pause")
	}
	b.settle()
	b.shot("paused")
	// Dragging the position shows the new place and keeps it.
	r := b.ui.find("player/seek")
	b.ui.down(r.at.x+4, r.at.y+8)
	b.ui.move(r.at.x+r.at.w*0.7, r.at.y+8)
	b.settle()
	b.ui.up(r.at.x+r.at.w*0.7, r.at.y+8)
	if _, _, at, length := b.player.status(); at/length < 0.65 || at/length > 0.75 {
		t.Fatal("seek went to", at, "of", length)
	}
	b.wait("seek", func() bool { return b.player.real > b.player.jumped && b.player.glance < 0 })
	// A resting pointer shows the reel at once, then the exact picture.
	b.wait("reel", func() bool { k, _ := b.clipKey(first); r := b.clips.reels.get(k); return r != nil && r.whole() })
	b.ui.down(r.at.x+r.at.w*0.2, r.at.y+8)
	b.settle()
	if b.player.glance < 0 {
		t.Fatal("dragging must not wait for a decoder")
	}
	b.wait("exact picture", func() bool { return b.player.glance < 0 && b.player.dragging })
	b.ui.up(r.at.x+r.at.w*0.2, r.at.y+8)
	if b.player.glance >= 0 {
		t.Fatal("letting go must keep the exact picture")
	}
	b.wait("seek back", func() bool { return b.player.real > b.player.jumped })
	b.key('F')
	if !b.player.large || b.h.commands[len(b.h.commands)-1] != "full" {
		t.Fatal("F does not fill the screen")
	}
	b.wait("resize", func() bool { return b.player.pic.w == 1040 })
	b.shot("theater")
	b.key(keyEscape)
	if b.player.large || b.player.name == "" {
		t.Fatal("Escape must only leave full screen")
	}
	if !b.player.dual() {
		t.Fatal("second track not found")
	}
	b.click("player/trim")
	b.wait("film strip", func() bool { return b.player.strip[stripFrames-1] != nil })
	x, y := b.at("trim/End")
	b.ui.down(x, y)
	b.ui.move(x-b.ui.find("trim/film").at.w/2, y)
	b.settle()
	b.ui.up(x-b.ui.find("trim/film").at.w/2, y)
	b.wait("trim picture", func() bool { return b.player.real > b.player.jumped && b.player.glance < 0 })
	b.shot("trim")
	if b.player.end < 1.5 || b.player.end > 2.5 {
		t.Fatal("trim end", b.player.end)
	}
	b.click("trim/save")
	b.wait("trim request", func() bool { return !b.busy })
	if q := b.last(); q.Action != "trim" || q.Name != first || q.End != b.player.end && b.player.cut {
		t.Fatal(q)
	}
	if b.player.cut {
		t.Fatal("trim tool stays open")
	}
	b.key(keyF2)
	b.shot("rename")
	b.keyDown('A', true, false)
	for _, r := range "Čtyři fragy" {
		b.ui.typedRune(r)
	}
	b.keyDown(keyBack, false, false)
	b.key(keyEnter)
	if b.sheet != nil || b.h.details[first].Title != "Čtyři frag" || !b.h.details[first].Favorite {
		t.Fatal("rename", b.h.details[first])
	}
	b.key(keyDelete)
	if b.sheet == nil || len(b.h.deleted) != 0 {
		t.Fatal("deleting must ask")
	}
	b.key(keyEnter) // Cancel has the focus in a destructive question.
	if len(b.h.deleted) != 0 || b.player.name == "" {
		t.Fatal("Enter must not delete")
	}
	b.key(keyDelete)
	b.click("sheet/ok")
	if len(b.h.deleted) != 1 || filepath.Base(b.h.deleted[0]) != first || b.player.name != "" || len(b.clips.all) != 4 {
		t.Fatal("delete", b.h.deleted)
	}
}

func TestSkimSelectAndSort(t *testing.T) {
	b := newBench(t, 1040, 700, 1, withClips(t))
	b.click("side/Clips")
	b.wait("previews", func() bool { return len(b.clips.cache) == 5 })
	second := b.clips.all[1].name
	d := b.h.details[second]
	d.Seconds = 4
	b.h.details[second] = d
	b.readClips()
	b.settle()
	pic := b.ui.find("clip/" + second).whole
	b.ui.move(pic.x+20, pic.y+40)
	b.wait("skim", func() bool { return b.clips.skim != nil && b.clips.skim.shown == 1 })
	b.ui.move(pic.x+pic.w-8, pic.y+40)
	b.wait("skim to the end", func() bool { return b.clips.skim.shown > 5 })
	b.shot("skim")
	b.ui.leave()
	b.settle()
	if b.clips.skim != nil {
		t.Fatal("skimming goes on without the pointer")
	}
	b.click("clips/filter")
	b.click("menu/Largest First")
	for i, c := range b.clips.shown {
		if c.size <= 0 || i > 0 && c.size > b.clips.shown[i-1].size {
			t.Fatal("not sorted by size", b.clips.shown)
		}
	}
	b.ui.leave()
	b.settle()
	b.shot("largest")
	b.click("clips/select")
	b.click("clip/" + b.clips.shown[0].name)
	b.click("clip/" + b.clips.shown[1].name)
	b.click("clip/" + b.clips.shown[2].name)
	b.click("clip/" + b.clips.shown[2].name)
	b.shot("select")
	if b.player.name != "" || len(b.clips.chosen()) != 2 {
		t.Fatal("selecting", b.clips.picked)
	}
	gone := b.clips.chosen()
	b.click("pick/delete")
	if b.sheet == nil || len(b.h.deleted) != 0 {
		t.Fatal("deleting must ask")
	}
	b.shot("delete")
	b.click("sheet/ok")
	if len(b.h.deleted) != 2 || filepath.Base(b.h.deleted[0]) != gone[0].name || len(b.clips.all) != 3 || b.clips.picking {
		t.Fatal(b.h.deleted, len(b.clips.all), b.clips.picking)
	}
	b.keyDown('A', true, false)
	b.settle()
	if len(b.clips.chosen()) != 3 {
		t.Fatal("Ctrl+A")
	}
	b.click("pick/love")
	for _, c := range b.clips.all {
		if !c.Favorite {
			t.Fatal("favorites", c)
		}
	}
	b.click("clips/select")
	b.key(keyEscape)
	if b.clips.picking {
		t.Fatal("Escape leaves selecting")
	}
}

func TestRecordingCheck(t *testing.T) {
	b := newBench(t, 1040, 700, 1, nil)
	b.click("side/Settings")
	b.shot("settings-check")
	b.click("set/check/button")
	b.shot("check0")
	if len(b.h.asked) != 0 {
		t.Fatal("the check must explain itself first")
	}
	b.click("sheet/ok")
	b.shot("check1")
	if b.last().Action != "test" || b.sheet == nil {
		t.Fatal(b.last())
	}
	b.h.state.Check = &checkReport{Stage: "recording", Done: 9, Of: 20}
	b.tick()
	b.settle()
	b.shot("check2")
	b.click("sheet/cancel")
	if b.h.state.Check != nil || b.sheet != nil {
		t.Fatal("cancel")
	}
	// A result opens by itself, with one fix.
	c := b.state.Config
	c.Shape = 0
	b.h.state.Config, b.h.state.Seconds = c, 0
	good := clipFindings{width: 1280, height: 720, tracks: 1, shots: 20, moving: true, peaks: []float64{-8}, timed: true, end: 0.011}
	b.h.state.Check = &checkReport{Stage: "done", Clip: "x", Lines: judge(good, c, checkLoad{1.4, 4}, 1, true)}
	b.tick()
	b.settle()
	b.shot("check3")
	b.click("sheet/ok")
	if b.state.Config.Shape != autoShape || b.h.state.Check != nil || b.sheet != nil {
		t.Fatal("fix", b.state.Config.Shape, b.sheet)
	}
	b.h.state.Check = &checkReport{Stage: "failed", Lines: []checkLine{explain("", "", c)}}
	b.tick()
	b.settle()
	b.shot("check4")
	b.key(keyEscape)
	b.tick()
	b.settle()
	if b.sheet != nil {
		t.Fatal("a seen result comes back")
	}
}

func TestUpdateInsideStudio(t *testing.T) {
	b := newBench(t, 1040, 700, 1, nil)
	b.click("side/Settings")
	b.click("part/General")
	b.scroll("Settings").goal = 9999
	b.settle()
	b.click("set/update/button")
	b.shot("update0")
	if b.sheet == nil || b.h.state.Update.Asked {
		t.Fatal("no answer")
	}
	b.h.state.Update = updateState{Stage: "available", Tag: "v9.9.9", Notes: []string{"Moving through a clip is instant", "A recording check that tells you in plain words whether picture and sound were recorded"}}
	b.wait("found", func() bool { return b.state.Update.Stage == "available" })
	b.shot("update1")
	b.click("sheet/ok")
	b.h.state.Update.Done = 31e6
	b.wait("progress", func() bool { return b.state.Update.Done > 0 })
	b.shot("update2")
	b.click("update/stop")
	b.click("sheet/ok")
	b.click("sheet/cancel") // Hide it. The sidebar keeps count.
	b.shot("update3")
	b.h.state.Update.Stage = "ready"
	b.wait("ready", func() bool { return b.state.Update.Stage == "ready" })
	if b.sheet != nil {
		t.Fatal("a download in the background must not interrupt")
	}
	b.click("side/update")
	b.shot("update4")
	b.click("sheet/ok")
	q := b.last()
	if q.Action != "install" || q.Name != "3 3" {
		t.Fatal(q)
	}
	again := newBench(t, 1040, 700, 1, func(h *fakeHost) { h.state.Resume = q.Name })
	if again.page != settingsPage || again.part != 3 {
		t.Fatal("Studio reopens on another page")
	}
}

func TestSettingsApplySafely(t *testing.T) {
	b := newBench(t, 1040, 700, 1, nil)
	b.click("side/Settings")
	b.click("preset/Quality")
	if b.sheet == nil || len(b.h.asked) != 0 {
		t.Fatal("a buffered replay must not be cleared silently")
	}
	b.key(keyEscape)
	if b.state.Config.Height != 720 {
		t.Fatal("cancelled change applied")
	}
	b.click("preset/Quality")
	b.click("sheet/ok")
	if c := b.state.Config; c.Height != 1080 || c.Mbps != 12 {
		t.Fatal(c)
	}
	b.h.state.Seconds = 0
	b.tick()
	b.settle()
	// Settings that do not touch the recording never ask.
	b.h.state.Seconds = 90
	b.tick()
	b.click("part/General")
	b.click("set/Battery saver")
	if !b.state.Config.BatterySaver || b.sheet != nil {
		t.Fatal("battery saver")
	}
	b.click("set/look")
	b.click("menu/Light")
	if b.state.Config.Look != 1 || b.ui.theme.dark {
		t.Fatal("light appearance")
	}
	b.click("part/Sound")
	b.click("set/Sound quality")
	b.click("menu/Off")
	b.click("sheet/ok")
	if b.state.Config.AudioKbps != 0 || b.ui.find("set/Microphone").click != nil {
		t.Fatal("the microphone needs sound")
	}
	// Automatic cleanup deletes for good, so it always asks and Cancel is the default.
	b.click("part/General")
	b.click("set/limit")
	b.click("menu/Above 10 GB")
	b.key(keyEnter)
	if b.state.Config.StorageGB != 0 {
		t.Fatal("cleanup turned on without a clear yes")
	}
}

func TestKeyboardOnly(t *testing.T) {
	b := newBench(t, 1040, 700, 1, nil)
	b.keyDown('4', true, false)
	b.settle()
	if b.page != settingsPage {
		t.Fatal("Ctrl+4")
	}
	seen := map[string]bool{}
	for i := 0; i < 60; i++ {
		b.key(keyTab)
		seen[b.ui.aim] = true
		if at := b.ui.aimRegion; at.name == "" {
			t.Fatal("no name for", at.id)
		}
		r := b.ui.find(b.ui.aim)
		if r.at.h < r.whole.h*0.9 {
			t.Fatal("focus is out of sight:", r.id, r.at, r.whole)
		}
	}
	for _, id := range []string{"side/Home", "part/Sound", "preset/Balanced", "set/Encoder", "set/Adaptive frame rate"} {
		if !seen[id] {
			t.Error("Tab never reaches", id)
		}
	}
	b.h.state.Seconds = 0
	b.tick()
	b.scroll("Settings").goal = 0
	b.settle()
	b.ui.focusOn(*b.ui.find("set/Replay length"))
	b.settle()
	b.shot("focus")
	b.key(keyEnter)
	b.key(keyDown)
	b.key(keyEnter)
	if b.state.Config.Seconds != 180 {
		t.Fatal(b.state.Config.Seconds)
	}
	if b.ui.aim != "set/Replay length" {
		t.Fatal("focus lost after a menu:", b.ui.aim)
	}
}

func TestFirstRunAndGames(t *testing.T) {
	b := newBench(t, 1040, 700, 1.5, func(h *fakeHost) {
		h.state.Games, h.state.Seconds, h.state.Status, h.state.Last, h.state.Game = nil, 0, "Add a game", "", ""
	})
	b.shot("welcome")
	b.click(`add/c:\riot games\valorant-win64-shipping.exe`)
	if len(b.state.Games) != 1 || b.last().Action != "add" {
		t.Fatal("add")
	}
	b.shot("empty")
	b.click("side/Clips")
	b.shot("noclips")
	b.click("side/Games")
	b.click("games/add")
	b.shot("add")
	b.key(keyEscape)
	b.click(`game/c:\riot games\valorant-win64-shipping.exe`)
	b.click("profile/Frame rate")
	b.click("menu/30 FPS")
	if p := b.state.Profiles[b.game]; !p[1].Set || p[1].Value != 30 || p[0].Set {
		t.Fatal(p)
	}
}

func TestLooks(t *testing.T) {
	b := newBench(t, 860, 560, 1.5, func(h *fakeHost) { withClips(t)(h); h.state.Config.Look = 2; h.bright = true })
	b.wait("preview", func() bool { return len(b.clips.cache) == 1 })
	b.shot("light-home")
	b.click("home/more")
	b.shot("light-menu")
	b.key(keyEscape)
	b.click("side/Clips")
	b.wait("previews", func() bool { return len(b.clips.cache) >= 3 })
	x, y := b.at("side/Clips")
	b.ui.wheel(x+400, y, 90, false)
	b.settle()
	b.shot("light-clips")
	b.click("side/Settings")
	b.shot("light-settings")
	b.alert("Settings changed elsewhere. Your change was not saved. Try it again.")
	b.settle()
	b.shot("light-alert")
}

// Repainting only what changed must give the same window as painting all of it.
func TestPartialRepaint(t *testing.T) {
	b := newBench(t, 900, 600, 1.25, withClips(t))
	compare := func(when string) {
		t.Helper()
		full := canvas{picture: newPicture(b.c.w, b.c.h)}
		full.draw(b.ui.ops)
		for i := range full.pix {
			if d := int(full.pix[i]) - int(b.c.pix[i]); d > 1 || d < -1 {
				t.Fatalf("%s: pixel %d,%d differs by %d", when, i/4%b.c.w, i/4/b.c.w, d)
			}
		}
	}
	frames := func(when string) {
		for i := 0; i < 12; i++ {
			b.drain()
			b.ui.advance(0.03)
			b.frame(b.w, b.d)
			b.c.draw(b.ui.ops)
			if i%4 == 1 {
				compare(when)
			}
		}
		b.settle()
		compare(when)
	}
	for _, id := range []string{"side/Clips", "clips/filter"} {
		x, y := b.at(id)
		b.ui.move(x, y)
		b.ui.down(x, y)
		b.ui.up(x, y)
		frames(id)
	}
	b.keyDown(keyEscape, false, false)
	frames("menu closing")
	b.ui.wheel(500, 300, 200, false)
	frames("scrolling")
	b.tell("check", "Replay saved", false)
	frames("toast")
	b.confirm("Delete?", "This is a question.", "Delete", true, func() {})
	frames("sheet")
}

func TestTextIsReadable(t *testing.T) {
	light := func(c ink) float64 {
		f := func(v ink) float64 {
			x := float64(v&255) / 255
			if x <= 0.04045 {
				return x / 12.92
			}
			return math.Pow((x+0.055)/1.055, 2.4)
		}
		return 0.2126*f(c>>24) + 0.7152*f(c>>16) + 0.0722*f(c>>8)
	}
	over := func(top, under ink) ink { return mixInk(under, top|255, float32(top&255)/255) | 255 }
	for _, th := range []theme{darkTheme, lightTheme} {
		card := over(th.cardTop, th.backTop)
		for name, p := range map[string][2]ink{"text": {th.text, card}, "second": {th.second, card}, "third": {th.third, card}, "accent": {th.accentText, card}, "red": {th.red, card},
			"button": {th.onAccent, th.accent}, "control": {th.text, over(th.controlHot, card)}, "sidebar": {th.second, over(th.hover, th.sidebar)}, "side third": {th.third, over(th.hover.fade(0.7), th.sidebar)}, "sheet": {th.second, th.sheet}} {
			a, b := light(p[0]), light(p[1])
			if r := (max(a, b) + 0.05) / (min(a, b) + 0.05); r < 4.5 {
				t.Errorf("dark %v %s: %.2f", th.dark, name, r)
			}
		}
	}
}

func BenchmarkFrames(b *testing.B) {
	h := &fakeHost{queue: make(chan func(), 100), details: map[string]clipInfo{}}
	h.state = panelState{Config: defaults, Effective: defaults, Games: []string{"a.exe"}, Folder: b.TempDir(), Seconds: 90}
	a := newApp(h, 2)
	c := canvas{picture: newPicture(2120, 1424)}
	draw := func() { a.ui.advance(1.0 / 60); a.frame(1060, 712); c.draw(a.ui.ops) }
	b.Run("idle", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			draw()
		}
	})
	b.Run("whole window", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			c.shown = nil
			draw()
		}
	})
}

func TestClipHeadings(t *testing.T) {
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.Local)
	for _, c := range []struct {
		at   string
		want string
	}{{"2026-12-29 00:10", "Today"}, {"2026-12-28 23:50", "Yesterday"}, {"2026-12-27 10:00", "Previous 7 Days"}, {"2026-12-22 08:00", "Previous 7 Days"}, {"2026-12-21 23:00", "December"}, {"2026-03-05 10:00", "March"}, {"2025-12-30 10:00", "December 2025"}} {
		at, _ := time.ParseInLocation("2006-01-02 15:04", c.at, time.Local)
		if got := period(at, now); got != c.want {
			t.Error(c.at, got, c.want)
		}
	}
}

func TestWindowShape(t *testing.T) {
	p := newPicture(200, 120)
	for i := range p.pix {
		p.pix[i] = 255
	}
	out := make([]byte, len(p.pix))
	p.present(out, area{0, 0, 200, 60}, 26) // In two parts, as partial repaints do.
	p.present(out, area{0, 60, 200, 120}, 26)
	alpha := func(x, y int) byte { return out[(y*200+x)*4+3] }
	for _, c := range [][2]int{{0, 0}, {199, 0}, {0, 119}, {199, 119}} {
		if alpha(c[0], c[1]) != 0 {
			t.Error("corner is not cut:", c)
		}
	}
	if alpha(100, 0) != 255 || alpha(0, 60) != 255 || alpha(8, 8) != 255 {
		t.Error("edges must stay solid")
	}
	for y := 0; y < 120; y++ {
		for x := 0; x < 200; x++ {
			o := (y*200 + x) * 4
			if alpha(x, y) != alpha(199-x, 119-y) || out[o] > out[o+3] {
				t.Fatal("uneven or not premultiplied at", x, y)
			}
		}
	}
	p.present(out, area{0, 0, 200, 120}, 0)
	if alpha(0, 0) != 255 {
		t.Error("an enlarged window has square corners")
	}
	const m = 44
	s := make([]byte, (300+2*m)*(200+2*m)*4)
	castShadow(s, 300, 200, m, 26, 12, 0.42)
	at := func(x, y int) byte { return s[(y*(300+2*m)+x)*4+3] }
	if at(194, m+100) != 0 || at(m+30, m+3) != 0 {
		t.Error("the shadow covers the window")
	}
	if at(0, 144) != 0 || at(194, 0) != 0 || at(194, 200+2*m-1) > 2 || at(194, m+203) <= at(194, m-4) || at(194, m+203) < 20 {
		t.Error("shadow", at(0, 144), at(194, 0), at(194, 200+2*m-1), at(194, m+203), at(194, m-4))
	}
}
