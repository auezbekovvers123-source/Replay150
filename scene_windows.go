package main

import (
	"fmt"
	"math"
	"os"
	"runtime/debug"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// labScene stands in for a game: a fullscreen DirectX 11 window that presents the
// way current games do. It runs until the benchmark asks it to stop.
func labScene(self bool) {
	defer func() {
		if e := recover(); e != nil {
			put("scene-failed.txt", fmt.Sprint(e))
		}
	}()
	debug.SetGCPercent(-1) // Nothing here allocates much, and a pause would look like a slow frame.
	user.NewProc("SetProcessDPIAware").Call()
	metric := func(i uintptr) int { n, _, _ := user.NewProc("GetSystemMetrics").Call(i); return int(n) }
	w, h := metric(0), metric(1)
	hwnd, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), uintptr(unsafe.Pointer(wide("PlayItBack test scene"))), 0x90000000, 0, 0, uintptr(w), uintptr(h), 0, 0, 0, 0)
	if hwnd == 0 {
		panic("Windows did not open its window.")
	}
	s := newScene(hwnd, w, h, self)
	raise := func() {
		for range 20 {
			if at, _, _ := foreground.Call(); at == hwnd {
				return
			}
			// Windows only lets the process that had the last input come to the front.
			user.NewProc("keybd_event").Call(18, 0, 0, 0)
			user.NewProc("SetForegroundWindow").Call(hwnd)
			user.NewProc("keybd_event").Call(18, 0, 2, 0)
			s.frame(0.1)
		}
	}
	raise()
	user.NewProc("ShowCursor").Call(0)
	// Every PC starts near the same FPS. Otherwise a slow one would sit at 5 FPS
	// and a fast one at 900, and the cost of recording could not be compared.
	load := 0.1
	for range 6 {
		n, start := 0, time.Now()
		for time.Since(start) < 1200*time.Millisecond {
			s.frame(load)
			n++
		}
		fps := float64(n) / time.Since(start).Seconds()
		load = min(max(load*min(max(fps/200, 0.1), 8), 0.01), 400)
	}
	raise()
	put("scene.txt", fmt.Sprintf("%d %.3f", hwnd, load))
	times := make([]int64, 0, 1<<20)
	slow, order := false, ""
	look := time.Now()
	for {
		if now := time.Now(); now.Sub(look) > 250*time.Millisecond {
			look = now
			if _, stop := got("stop.txt"); stop {
				break
			}
			if now, _ := got("hook.txt"); now != order {
				if order = now; s.hook != nil {
					s.hook.stop(s)
					s.hook = nil
				}
				if order != "" {
					s.hook = s.hookStart(order)
				}
			}
			if self {
				_, slow = got("slow.txt")
			}
			if key, _, _ := user.NewProc("GetAsyncKeyState").Call(27); key&0x8000 != 0 {
				if at, _, _ := foreground.Call(); at == hwnd {
					break
				}
			}
		}
		if slow {
			for t := time.Now(); time.Since(t) < 3*time.Millisecond; {
			}
		}
		s.frame(load)
		if self && len(times) < cap(times) {
			times = append(times, counter())
		}
	}
	user.NewProc("DestroyWindow").Call(hwnd)
	if self {
		var b strings.Builder
		for _, t := range times {
			fmt.Fprintln(&b, t)
		}
		put("truth.txt", b.String())
		put("presents.txt", fmt.Sprintf("0x%x, flags 0x%x", uint32(s.result), s.flags))
	}
	os.Exit(0)
}

type sceneView struct {
	swap, ctx, view, clock uintptr
	dev, buf               uintptr
	hook                   *sceneHook
	flags                  uintptr
	w, h                   int
	result                 uintptr // What Windows said about the last frame.
	start                  time.Time
}

func newScene(hwnd uintptr, w, h int, self bool) *sceneView {
	s := &sceneView{w: w, h: h, start: time.Now()}
	desc := struct {
		Fields [12]uint32
		Window uintptr
		Rest   [4]uint32 // Windowed, flip and discard, tearing allowed.
	}{[12]uint32{uint32(w), uint32(h), 0, 1, 28, 0, 0, 1, 0, 32, 3, 0}, hwnd, [4]uint32{1, 4, 2048, 0}}
	var card, kind uintptr
	if self {
		kind = 5 // Windows' own software renderer. A test machine may have no graphics card.
	} else {
		card = gpu()
		defer com(card, 2)
	}
	var dev, buf uintptr
	create := func() uintptr {
		hr, _, _ := syscall.NewLazyDLL("d3d11.dll").NewProc("D3D11CreateDeviceAndSwapChain").Call(card, kind, 0, 0, 0, 0, 7, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&s.swap)), uintptr(unsafe.Pointer(&dev)), 0, uintptr(unsafe.Pointer(&s.ctx)))
		return hr
	}
	s.flags = 0x200
	if int32(create()) < 0 { // Tearing needs a newer driver.
		desc.Rest[2], s.flags = 0, 0
		checkHR(create())
	}
	texture := syscall.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
	checkHR(com(s.swap, 9, 0, uintptr(unsafe.Pointer(&texture)), uintptr(unsafe.Pointer(&buf))))
	checkHR(com(dev, 9, buf, 0, uintptr(unsafe.Pointer(&s.view))))
	s.dev, s.buf = dev, buf
	com(s.ctx, 24, 4) // Triangles.
	about := [6]uint32{16, 2, 4, 0x10000, 0, 0}
	checkHR(com(dev, 3, uintptr(unsafe.Pointer(&about)), 0, uintptr(unsafe.Pointer(&s.clock))))
	com(s.ctx, 7, 0, 1, uintptr(unsafe.Pointer(&s.clock)))
	make_ := func(entry string, index int) uintptr {
		var blob, out uintptr
		hr, _, _ := syscall.NewLazyDLL("d3dcompiler_47.dll").NewProc("D3DCompile").Call(uintptr(unsafe.Pointer(syscall.StringBytePtr(scene))), uintptr(len(scene)), 0, 0, 0, uintptr(unsafe.Pointer(syscall.StringBytePtr(entry))), uintptr(unsafe.Pointer(syscall.StringBytePtr(entry+"_5_0"))), 0, 0, uintptr(unsafe.Pointer(&blob)), 0)
		checkHR(hr)
		defer com(blob, 2)
		checkHR(com(dev, index, com(blob, 3), com(blob, 4), 0, uintptr(unsafe.Pointer(&out))))
		return out
	}
	com(s.ctx, 11, make_("vs", 12), 0, 0)
	com(s.ctx, 9, make_("ps", 15), 0, 0)
	return s
}

// frame draws the picture load times. The rest after the point is a narrower strip.
func (s *sceneView) frame(load float64) {
	var msg [8]uintptr
	for {
		if v, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); v == 0 {
			break
		}
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
	t := math.Mod(time.Since(s.start).Seconds(), 12) // As long as one test, so each sees the same pictures.
	com(s.ctx, 33, 1, uintptr(unsafe.Pointer(&s.view)), 0)
	glow := float32(0.15 + 0.15*math.Sin(t*math.Pi))
	color := [4]float32{glow, glow / 2, 0.2, 1}
	com(s.ctx, 50, s.view, uintptr(unsafe.Pointer(&color)))
	var mapped struct {
		Data       *[4]float32
		Row, Depth uint32
	}
	checkHR(com(s.ctx, 14, s.clock, 0, 4, 0, uintptr(unsafe.Pointer(&mapped))))
	*mapped.Data = [4]float32{float32(t)}
	com(s.ctx, 15, s.clock, 0)
	for left := load; left > 0.001; left-- {
		area := [6]float32{0, 0, float32(float64(s.w) * min(left, 1)), float32(s.h), 0, 1}
		com(s.ctx, 44, 1, uintptr(unsafe.Pointer(&area)))
		com(s.ctx, 13, 3, 0)
	}
	if s.hook != nil {
		s.hook.step(s)
	}
	if s.result = com(s.swap, 8, 0, s.flags); int32(s.result) < 0 {
		panic(fmt.Sprintf("Windows stopped showing it (0x%x).", uint32(s.result)))
	}
}
