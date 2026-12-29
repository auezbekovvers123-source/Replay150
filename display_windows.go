package main

import (
	"syscall"
	"unsafe"
)

// view is what can change when a game switches the screen. Reading it is cheap.
type view struct {
	size    [2]int32
	display uintptr
	area    [4]int32
}

func viewOf(hwnd uintptr) view {
	v := view{size: windowSize(hwnd), display: displayFor(hwnd)}
	info := new([10]uint32)
	info[0] = 40
	if ok, _, _ := user.NewProc("GetMonitorInfoW").Call(v.display, uintptr(unsafe.Pointer(info))); ok != 0 {
		v.area = [4]int32{int32(info[1]), int32(info[2]), int32(info[3]), int32(info[4])}
	}
	return v
}

// onScreen is false for a window that is closed, hidden or minimized.
func onScreen(hwnd uintptr) bool {
	shown, _, _ := user.NewProc("IsWindowVisible").Call(hwnd)
	small, _, _ := user.NewProc("IsIconic").Call(hwnd)
	return shown != 0 && small == 0
}

// screenStretch finds the panel's shape when the display under a window runs a
// mode of another shape and Windows fills the panel with it, as with stretched
// 4:3. Zero means the picture is shown as it is.
func screenStretch(hwnd uintptr) [2]int {
	call := func(name string, a ...uintptr) uintptr {
		p := user.NewProc(name)
		if p.Find() != nil {
			return 1
		}
		v, _, _ := p.Call(a...)
		return v
	}
	info := new([104]byte) // MONITORINFOEXW, whose name says which display this is.
	*(*uint32)(unsafe.Pointer(info)) = 104
	if call("GetMonitorInfoW", displayFor(hwnd), uintptr(unsafe.Pointer(info))) == 0 {
		return [2]int{}
	}
	name := syscall.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&info[40])), 32))
	type path struct {
		sourceAdapter       [2]uint32
		source, sourceMode  uint32
		sourceFlags         uint32
		targetAdapter       [2]uint32
		target, targetMode  uint32
		kind, turn, scaling uint32
		rate                [2]uint32
		lines, available    uint32
		targetFlags, inUse  uint32
	}
	type mode struct {
		kind, id uint32
		adapter  [2]uint32
		w, h     uint32
		rest     [10]uint32
	}
	var paths [32]path
	var modes [64]mode
	np, nm := uint32(len(paths)), uint32(len(modes))
	const active = 2
	if call("QueryDisplayConfig", active, uintptr(unsafe.Pointer(&np)), uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&nm)), uintptr(unsafe.Pointer(&modes)), 0) != 0 {
		return [2]int{}
	}
	for _, p := range paths[:min(np, 32)] {
		if p.sourceMode >= nm || modes[p.sourceMode].kind != 1 {
			continue
		}
		source := &struct {
			kind, size uint32
			adapter    [2]uint32
			id         uint32
			name       [32]uint16
		}{kind: 1, size: 84, adapter: p.sourceAdapter, id: p.source}
		if call("DisplayConfigGetDeviceInfo", uintptr(unsafe.Pointer(source))) != 0 || syscall.UTF16ToString(source.name[:]) != name {
			continue
		}
		native := &struct {
			kind, size uint32
			adapter    [2]uint32
			id         uint32
			w, h, pad  uint32
			signal     [6]uint64
		}{kind: 3, size: 80, adapter: p.targetAdapter, id: p.target}
		if call("DisplayConfigGetDeviceInfo", uintptr(unsafe.Pointer(native))) != 0 {
			return [2]int{}
		}
		panel := [2]int{int(native.w), int(native.h)}
		if p.turn == 2 || p.turn == 4 { // Turned by 90 degrees.
			panel[0], panel[1] = panel[1], panel[0]
		}
		return stretchedShape([2]int{int(modes[p.sourceMode].w), int(modes[p.sourceMode].h)}, panel, p.scaling)
	}
	return [2]int{}
}
