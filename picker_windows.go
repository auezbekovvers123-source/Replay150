package main

import (
	"sort"
	"syscall"
	"unsafe"
)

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
