package main

import (
	"fmt"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const pickPage = 6

func (d *desk) pickerControls() {
	d.label(pickPage, 170, "", 216, 26, 405, 44, d.heading)
	d.label(pickPage, 172, "", 218, 84, 620, 70, 0)
	d.add(pickPage, 171, "LISTBOX", "", 0x210151, 218, 170, 620, 196, 0)
	send(d.controls[171], 0x1a0, 0, uintptr(d.px(32)))
	d.button(pickPage, 173, "Add game", 218, 384, 200)
	d.section(pickPage, &d.canCancel, func() { d.button(pickPage, 174, "Back to Games", 430, 384, 200) })
	d.caption(pickPage, 176, "", 218, 446, 620, 44)
	d.caption(pickPage, 175, "", 218, 504, 620, 44)
}

var found []string
var collectWindow = syscall.NewCallback(func(w, _ uintptr) uintptr {
	// Top-level, visible, titled and not hidden by the desktop compositor.
	if win("IsWindowVisible", w) == 0 || win("GetWindow", w, 4) != 0 || win("GetWindowTextLengthW", w) == 0 {
		return 1
	}
	var cloaked uint32
	if p := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute"); p.Find() == nil {
		p.Call(w, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
	}
	if path := processPath(w); cloaked == 0 && pickable(path) {
		found = append(found, path)
	}
	return 1
})

// runningApps lists candidates that are not remembered, known games first.
func runningApps(remembered []string) []string {
	found = nil
	win("EnumWindows", collectWindow, 0)
	seen := map[string]bool{}
	for _, path := range remembered {
		seen[path] = true
	}
	var out []string
	for _, path := range found {
		if !seen[path] {
			seen[path] = true
			out = append(out, path)
		}
	}
	known := func(path string) bool {
		for _, name := range knownGames {
			if gameLabel(path) == name {
				return true
			}
		}
		return false
	}
	sort.Slice(out, func(i, j int) bool {
		if a, b := known(out[i]), known(out[j]); a != b {
			return a
		}
		return out[i] < out[j]
	})
	return out
}
func (d *desk) showRunning() {
	c := d.current.Config
	d.text(170, "Add a game")
	if len(d.current.Games) == 0 {
		d.text(170, "Add your first game")
	}
	d.text(172, fmt.Sprintf("1.  Start your game. It appears below within a second.\r\n2.  Select it and choose Add game.\r\n3.  Play, then press Alt + F%d to save the last %s.", c.SaveKey, nativeOption(3, c.Seconds)))
	audio := "Audio recording is off."
	if c.AudioKbps > 0 && c.Source == 0 {
		audio = "Desktop audio is recorded and includes calls."
	} else if c.AudioKbps > 0 {
		audio = "Only the game's audio is recorded."
	}
	d.text(175, audio+" The microphone is "+strings.ToLower(nativeOption(9, c.Mic))+". Change this in Recording.")
	previous := d.selected(171, d.running)
	next := runningApps(d.current.Games)
	if d.running != nil && strings.Join(next, "\n") == strings.Join(d.running, "\n") {
		return
	}
	d.running = append([]string{}, next...)
	labels := make([]string, len(next))
	for i, path := range next {
		labels[i] = gameLabel(path) + "\t" + path
	}
	d.list(171, labels)
	for i, path := range next {
		if path == previous {
			send(d.controls[171], 0x186, uintptr(i), 0)
		}
	}
	d.enable(len(next) > 0, 173)
	hint := "Only apps you add are recorded, and only while they are focused."
	if len(next) == 0 {
		hint = "No games found yet. Start one, or press Ctrl + Alt + F" + fmt.Sprint(c.GameKey) + " inside it."
	}
	d.text(176, hint)
}
