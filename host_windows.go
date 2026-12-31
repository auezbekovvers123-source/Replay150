package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// The Windows side of Studio: one window, its input, and the few system services
// the interface asks for. Everything visible is drawn by the portable code.

var gdi = syscall.NewLazyDLL("gdi32.dll")
var dwm = syscall.NewLazyDLL("dwmapi.dll")
var shell32 = syscall.NewLazyDLL("shell32.dll")

// Looking a function up by name costs more than most calls, so keep the result.
var procs sync.Map

func proc(dll *syscall.LazyDLL, name string) *syscall.LazyProc {
	if p, ok := procs.Load(name); ok {
		return p.(*syscall.LazyProc)
	}
	p := dll.NewProc(name)
	procs.Store(name, p)
	return p
}

// Many Windows calls run our window code before they return, and that can move
// Go's stack. The directive keeps variables passed by address on the heap, so
// Windows never writes to where one used to be.
//
//go:uintptrescapes
func win(name string, a ...uintptr) uintptr { v, _, _ := proc(user, name).Call(a...); return v }

//go:uintptrescapes
func paint(name string, a ...uintptr) uintptr { v, _, _ := proc(gdi, name).Call(a...); return v }

//go:uintptrescapes
func sys(name string, a ...uintptr) uintptr { v, _, _ := proc(kernel, name).Call(a...); return v }

//go:uintptrescapes
func compositor(name string, a ...uintptr) bool {
	p := proc(dwm, name)
	if p.Find() != nil {
		return false
	}
	v, _, _ := p.Call(a...)
	return int32(v) >= 0
}

type rect struct{ left, top, right, bottom int32 }
type winClass struct {
	size, style                                      uint32
	proc                                             uintptr
	classExtra, winExtra                             int32
	instance, icon, cursor, brush, menu, name, small uintptr
}
type monitorInfo struct {
	size       uint32
	area, work rect
	flags      uint32
}

const (
	runMessage   = 0x8001
	frameMessage = 0x8002
	leastWide    = 860
	leastTall    = 560
)

type studio struct {
	w, proxy uintptr // The proxy holds keyboard focus and tells screen readers what is focused.
	app      *app
	canvas   canvas
	scale    float32
	in       *json.Decoder
	out      *json.Encoder

	lock  sync.Mutex
	queue []func()

	awake    bool
	wakeUp   chan bool
	goOn     chan bool
	last     time.Time
	tracking bool
	at       rect // Where the window is.
	before   rect // Where it was before it was enlarged.
	zoomed   bool
	full     bool
	drawing  bool
	drag     uintptr // 0, 2 to move, or the resize border being pulled.
	grab     [2]float32
	from     rect
	pixels   surface
	shade    uintptr // A second window below this one, holding only the shadow.
	shadow   surface
	modal    bool
	high     uint16 // First half of a character outside the basic range.
	spoken   string
	cursors  [8]uintptr
}

var window *studio

// Services.

func (s *studio) call(q panelRequest) panelState {
	var r panelState
	if s.out.Encode(q) != nil || s.in.Decode(&r) != nil {
		os.Exit(0) // The recorder has gone.
	}
	return r
}
func (s *studio) post(f func()) {
	s.lock.Lock()
	s.queue = append(s.queue, f)
	s.lock.Unlock()
	win("PostMessageW", s.w, runMessage, 0, 0)
}
func (s *studio) after(d time.Duration, f func()) { time.AfterFunc(d, func() { s.post(f) }) }
func (s *studio) open(path string) bool {
	r, _, _ := proc(shell32, "ShellExecuteW").Call(s.w, 0, uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
	return r > 32
}
func (s *studio) show(path string) {
	if !exists(path) {
		s.open(filepath.Dir(path))
		return
	}
	c := exec.Command(join(os.Getenv("SystemRoot"), "explorer.exe"))
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if c.Start() == nil {
		go c.Wait()
	}
}

type fileOperation struct {
	window   uintptr
	action   uint32
	from, to uintptr
	flags    uint16
	aborted  int32
	maps     uintptr
	title    uintptr
}

func (s *studio) recycle(path string) error {
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0)
	// Silent, undoable, but Windows still warns before a permanent delete.
	op := &fileOperation{window: s.w, action: 3, from: uintptr(unsafe.Pointer(&from[0])), flags: 0x4454}
	s.modal = true
	code, _, _ := proc(shell32, "SHFileOperationW").Call(uintptr(unsafe.Pointer(op)))
	s.modal = false
	runtime.KeepAlive(from)
	if code != 0 || op.aborted != 0 {
		return fmt.Errorf("Not deleted. Another app may be using the clip")
	}
	return nil
}
func (s *studio) folder(start string) string {
	class := syscall.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iid := syscall.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	itemID := syscall.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	out := new([4]uintptr)
	ole := syscall.NewLazyDLL("ole32.dll")
	if hr, _, _ := ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&class)), 0, 1, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&out[0]))); int32(hr) < 0 {
		return ""
	}
	dialog := out[0]
	defer com(dialog, 2)
	com(dialog, 9, 0x20|0x40|0x800) // Existing folders on this computer.
	com(dialog, 17, uintptr(unsafe.Pointer(wide("Choose where clips are saved"))))
	if hr, _, _ := proc(shell32, "SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(wide(start))), 0, uintptr(unsafe.Pointer(&itemID)), uintptr(unsafe.Pointer(&out[1]))); int32(hr) >= 0 {
		com(dialog, 12, out[1])
		com(out[1], 2)
	}
	s.modal = true
	hr := com(dialog, 3, s.w)
	s.modal = false
	if int32(hr) < 0 || int32(com(dialog, 20, uintptr(unsafe.Pointer(&out[2])))) < 0 {
		return ""
	}
	defer com(out[2], 2)
	if int32(com(out[2], 5, 0x80058000, uintptr(unsafe.Pointer(&out[3])))) < 0 {
		return ""
	}
	defer ole.NewProc("CoTaskMemFree").Call(out[3])
	return readWide(out[3])
}
func readWide(p uintptr) string {
	var s []uint16
	for ; p != 0; p += 2 {
		c := *(*uint16)(unsafe.Pointer(p))
		if c == 0 {
			break
		}
		s = append(s, c)
	}
	return syscall.UTF16ToString(s)
}
func (s *studio) running(known []string) []string { return runningApps(known) }

// appIcon reads the icon a game ships with.
func (s *studio) appIcon(path string) *picture {
	const n = 96
	var icon, id uintptr
	if c := win("PrivateExtractIconsW", uintptr(unsafe.Pointer(wide(path))), 0, n, n, uintptr(unsafe.Pointer(&icon)), uintptr(unsafe.Pointer(&id)), 1, 0); int32(c) < 1 || icon == 0 {
		return nil
	}
	defer win("DestroyIcon", icon)
	header := [10]int32{40, n, -n, 32<<16 | 1}
	var bits uintptr
	dc := paint("CreateCompatibleDC", 0)
	defer paint("DeleteDC", dc)
	bmp := paint("CreateDIBSection", dc, uintptr(unsafe.Pointer(&header[0])), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 {
		return nil
	}
	defer paint("DeleteObject", bmp)
	old := paint("SelectObject", dc, bmp)
	win("DrawIconEx", dc, 0, 0, icon, n, n, 0, 0, 3)
	paint("GdiFlush")
	p := &picture{w: n, h: n, soft: true, pix: append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(bits)), n*n*4)...)}
	paint("SelectObject", dc, old)
	clear := true
	for i := 3; i < len(p.pix); i += 4 {
		clear = clear && p.pix[i] == 0
	}
	for i := 0; clear && i < len(p.pix); i += 4 { // Icons from before alpha channels.
		if p.pix[i]|p.pix[i+1]|p.pix[i+2] != 0 {
			p.pix[i+3] = 255
		}
	}
	return p
}

var usageLast struct {
	cpu uint64
	at  time.Time
	pid int
}

func (s *studio) usage(state panelState) (string, string) {
	var memory, cpu uint64
	for _, id := range []int{state.PID, state.CapturePID} {
		h, err := syscall.OpenProcess(0x1010, false, uint32(id))
		if id == 0 || err != nil {
			continue
		}
		var t [4]uint64
		if sys("GetProcessTimes", uintptr(h), uintptr(unsafe.Pointer(&t[0])), uintptr(unsafe.Pointer(&t[1])), uintptr(unsafe.Pointer(&t[2])), uintptr(unsafe.Pointer(&t[3]))) != 0 {
			cpu += t[2] + t[3]
		}
		var m [10]uint64
		m[0] = 80
		sys("K32GetProcessMemoryInfo", uintptr(h), uintptr(unsafe.Pointer(&m[0])), 80)
		memory += m[2]
		syscall.CloseHandle(h)
	}
	load, now, l := "Measuring…", time.Now(), &usageLast
	if dt := now.Sub(l.at).Seconds(); l.pid == state.CapturePID && cpu >= l.cpu && dt > 0.25 && dt < 60 {
		load = fmt.Sprintf("%.1f%%", float64(cpu-l.cpu)/1e5/dt/float64(runtime.NumCPU()))
	}
	l.at, l.cpu, l.pid = now, cpu, state.CapturePID
	return load, fmt.Sprintf("%.0f MB", float64(memory)/1e6)
}
func (s *studio) copyText(text string) {
	u := utf16.Encode([]rune(text + "\x00"))
	if win("OpenClipboard", s.w) == 0 {
		return
	}
	defer win("CloseClipboard")
	win("EmptyClipboard")
	h := sys("GlobalAlloc", 2, uintptr(len(u)*2))
	if p := sys("GlobalLock", h); p != 0 {
		copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u)), u)
		sys("GlobalUnlock", h)
		win("SetClipboardData", 13, h)
	}
}

// copyFile puts a file on the clipboard, as File Explorer does.
func (s *studio) copyFile(path string) bool {
	for try := 0; win("OpenClipboard", s.w) == 0; try++ { // Clipboard tools hold it for a moment.
		if try == 20 {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer win("CloseClipboard")
	win("EmptyClipboard")
	put := func(format uintptr, data []byte) bool {
		h := sys("GlobalAlloc", 2, uintptr(len(data)))
		p := sys("GlobalLock", h)
		if p == 0 {
			return false
		}
		copy(unsafe.Slice((*byte)(unsafe.Pointer(p)), len(data)), data)
		sys("GlobalUnlock", h)
		return win("SetClipboardData", format, h) != 0
	}
	list := make([]byte, 20) // DROPFILES: where the list starts, then a flag for wide text.
	list[0], list[16] = 20, 1
	for _, c := range utf16.Encode([]rune(path + "\x00\x00")) {
		list = append(list, byte(c), byte(c>>8))
	}
	if !put(15, list) {
		return false
	}
	put(win("RegisterClipboardFormatW", uintptr(unsafe.Pointer(wide("Preferred DropEffect")))), []byte{1, 0, 0, 0}) // Copy, never move.
	return true
}
func (s *studio) pasteText() string {
	if win("OpenClipboard", s.w) == 0 {
		return ""
	}
	defer win("CloseClipboard")
	h := win("GetClipboardData", 13)
	if h == 0 {
		return ""
	}
	defer sys("GlobalUnlock", h)
	return readWide(sys("GlobalLock", h))
}
func (s *studio) command(ctx context.Context, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, engine, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x4000} // Below normal, so a game goes first.
	return c
}
func (s *studio) speaker() (speaker, error) { return openSpeaker() }
func (s *studio) sound(wav []byte)          { signal(settings{SaveSound: 1}, wav) }
func (s *studio) light() bool {
	var v, size uint32 = 1, 4
	r, _, _ := syscall.NewLazyDLL("advapi32.dll").NewProc("RegGetValueW").Call(0x80000001, uintptr(unsafe.Pointer(wide(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`))), uintptr(unsafe.Pointer(wide("AppsUseLightTheme"))), 0x10, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&size)))
	return r == 0 && v == 1
}
func (s *studio) window(command string) {
	switch command {
	case "close":
		win("PostMessageW", s.w, 16, 0, 0)
	case "minimize":
		win("ShowWindow", s.w, 6)
	case "zoom":
		if s.full {
			return
		}
		if s.zoomed = !s.zoomed; s.zoomed {
			s.before = s.at
			s.move(s.monitor().work)
		} else {
			s.move(s.before)
		}
	case "full":
		if s.full {
			return
		}
		s.full = true
		s.from = s.at
		s.move(s.monitor().area)
	case "normal":
		if !s.full {
			return
		}
		s.full = false
		s.move(s.from)
	}
}
func (s *studio) monitor() monitorInfo {
	m := monitorInfo{size: 40}
	win("GetMonitorInfoW", win("MonitorFromWindow", s.w, 2), uintptr(unsafe.Pointer(&m)))
	return m
}

// Drawing.

// surface is a bitmap that Windows can show with see-through pixels.
type surface struct {
	w, h         int
	dc, bmp, old uintptr
	pix          []byte
}

func (f *surface) size(w, h int) bool {
	if f.w == w && f.h == h {
		return f.pix != nil
	}
	f.free()
	header := [10]int32{40, int32(w), int32(-h), 32<<16 | 1}
	var bits uintptr
	f.dc = paint("CreateCompatibleDC", 0)
	f.bmp = paint("CreateDIBSection", f.dc, uintptr(unsafe.Pointer(&header[0])), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if f.bmp == 0 {
		f.free()
		return false
	}
	f.old = paint("SelectObject", f.dc, f.bmp)
	f.w, f.h, f.pix = w, h, unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	return true
}
func (f *surface) free() {
	if f.bmp != 0 {
		paint("SelectObject", f.dc, f.old)
		paint("DeleteObject", f.bmp)
	}
	if f.dc != 0 {
		paint("DeleteDC", f.dc)
	}
	*f = surface{}
}

// show gives a window its place, size and pixels in one step.
func (f *surface) show(w uintptr, x, y int32, dirty *rect) {
	paint("GdiFlush")
	blend := uint32(1<<24 | 255<<16) // Per-pixel alpha.
	to, size, from := [2]int32{x, y}, [2]int32{int32(f.w), int32(f.h)}, [2]int32{}
	info := struct { // Real pointers, so the collector keeps what they lead to in place.
		bytes    uint32
		screen   uintptr
		to, size unsafe.Pointer
		dc       uintptr
		from     unsafe.Pointer
		key      uint32
		blend    unsafe.Pointer
		flags    uint32
		dirty    unsafe.Pointer
	}{to: unsafe.Pointer(&to), size: unsafe.Pointer(&size), dc: f.dc, from: unsafe.Pointer(&from), blend: unsafe.Pointer(&blend), flags: 2, dirty: unsafe.Pointer(dirty)}
	info.bytes = uint32(unsafe.Sizeof(info))
	win("UpdateLayeredWindowIndirect", w, uintptr(unsafe.Pointer(&info)))
}

// render draws one frame now. It returns true while something is moving.
func (s *studio) render() bool {
	w, h := int(s.at.right-s.at.left), int(s.at.bottom-s.at.top)
	if s.drawing || w <= 0 || h <= 0 {
		return false
	}
	s.drawing = true
	defer func() { s.drawing = false }()
	if s.canvas.picture == nil || s.canvas.w != w || s.canvas.h != h {
		s.canvas = canvas{picture: newPicture(w, h)}
	}
	if !s.pixels.size(w, h) {
		return false
	}
	s.app.corner = windowEdge
	if s.zoomed || s.full {
		s.app.corner = 0
	}
	busy := s.app.frame(float32(w)/s.scale, float32(h)/s.scale)
	var all area
	for _, d := range s.canvas.draw(s.app.ui.ops) {
		if d = d.cut(area{0, 0, w, h}); d.empty() {
			continue
		}
		s.canvas.present(s.pixels.pix, d, s.app.corner*s.scale)
		if all.empty() {
			all = d
		} else {
			all = area{min(all.x0, d.x0), min(all.y0, d.y0), max(all.x1, d.x1), max(all.y1, d.y1)}
		}
	}
	if !all.empty() {
		s.pixels.show(s.w, s.at.left, s.at.top, &rect{int32(all.x0), int32(all.y0), int32(all.x1), int32(all.y1)})
	}
	s.speak()
	return busy
}

// move puts the window somewhere else, drawn at its new size.
func (s *studio) move(to rect) {
	same := to.right-to.left == s.at.right-s.at.left && to.bottom-to.top == s.at.bottom-s.at.top
	s.at = to
	if same {
		win("SetWindowPos", s.w, 0, uintptr(to.left), uintptr(to.top), 0, 0, 0x15)
	}
	s.canvas.shown = nil // The corners may have changed.
	if !same {
		s.render()
		s.wake()
	}
	s.castShadow()
}

// castShadow keeps the shadow under the window.
func (s *studio) castShadow() {
	if s.shade == 0 {
		return
	}
	if s.zoomed || s.full || win("IsWindowVisible", s.w) == 0 || win("IsIconic", s.w) != 0 {
		win("ShowWindow", s.shade, 0)
		return
	}
	w, h, m := int(s.at.right-s.at.left), int(s.at.bottom-s.at.top), int(shadowSize*s.scale)
	fresh := s.shadow.w != w+2*m || s.shadow.h != h+2*m
	if !s.shadow.size(w+2*m, h+2*m) {
		return
	}
	x, y := s.at.left-int32(m), s.at.top-int32(m)
	if fresh {
		castShadow(s.shadow.pix, w, h, m, windowEdge*s.scale, shadowDown*s.scale, 0.42)
		s.shadow.show(s.shade, x, y, nil)
	}
	win("SetWindowPos", s.shade, s.w, uintptr(x), uintptr(y), 0, 0, 0x51) // Right behind, without focus.
}

// pull follows the pointer while the window is moved or resized.
func (s *studio) pull() {
	var p [2]int32
	win("GetCursorPos", uintptr(unsafe.Pointer(&p)))
	if s.drag == 2 {
		w, h := s.at.right-s.at.left, s.at.bottom-s.at.top
		if s.zoomed {
			if y := p[1] - s.at.top; math.Abs(float64(float32(y)-s.grab[1]*s.scale)) < 8*float64(s.scale) {
				return
			}
			// Pulled off the top, it returns to its size under the pointer.
			s.zoomed = false
			small := s.before.right - s.before.left
			s.grab[0] *= float32(small) / float32(w)
			w, h = small, s.before.bottom-s.before.top
		}
		x, y := p[0]-int32(s.grab[0]*s.scale), p[1]-int32(s.grab[1]*s.scale)
		s.move(rect{x, y, x + w, y + h})
		return
	}
	dx, dy := p[0]-int32(s.grab[0]), p[1]-int32(s.grab[1])
	r, w, h := s.from, int32(leastWide*s.scale), int32(leastTall*s.scale)
	switch s.drag {
	case 10, 13, 16:
		r.left = min(r.left+dx, r.right-w)
	case 11, 14, 17:
		r.right = max(r.right+dx, r.left+w)
	}
	switch s.drag {
	case 12, 13, 14:
		r.top = min(r.top+dy, r.bottom-h)
	case 15, 16, 17:
		r.bottom = max(r.bottom+dy, r.top+h)
	}
	if r != s.at {
		s.move(r)
	}
}

// drop ends a move. Like other windows, it fills the screen from the top edge and
// half of it from a side.
func (s *studio) drop() {
	moved := s.drag == 2 && s.at != s.from
	s.drag = 0
	if !moved || s.zoomed {
		return
	}
	var p [2]int32
	win("GetCursorPos", uintptr(unsafe.Pointer(&p)))
	m := monitorInfo{size: 40}
	win("GetMonitorInfoW", win("MonitorFromPoint", uintptr(uint32(p[0]))|uintptr(uint32(p[1]))<<32, 2), uintptr(unsafe.Pointer(&m)))
	half := m.work
	middle := (half.left + half.right) / 2
	switch {
	case p[1] <= m.area.top+1:
		s.zoomed, s.before = true, s.from
		s.move(m.work)
	case p[0] <= m.area.left+1 && float32(middle-half.left) >= leastWide*s.scale:
		half.right = middle
		s.move(half)
	case p[0] >= m.area.right-2 && float32(half.right-middle) >= leastWide*s.scale:
		half.left = middle
		s.move(half)
	}
}

// speak passes the focused control or a message to screen readers.
func (s *studio) speak() {
	text := s.app.ui.aimRegion.name
	if s.app.ui.announced != "" {
		text = s.app.ui.announced
		s.app.ui.announced = ""
	} else if s.app.menu != nil {
		return
	}
	if text == "" || text == s.spoken {
		return
	}
	s.spoken = text
	win("SetWindowTextW", s.proxy, uintptr(unsafe.Pointer(wide(text))))
	win("NotifyWinEvent", 0x8005, s.proxy, ^uintptr(3), 0) // Focus moved, on the client object.
}

// wake keeps frames coming, one per screen refresh, until nothing moves.
func (s *studio) wake() {
	if !s.awake {
		s.awake = true
		s.last = time.Now()
		s.wakeUp <- true
	}
}
func (s *studio) pace() {
	for range s.wakeUp {
		for {
			start := time.Now()
			if !compositor("DwmFlush") || time.Since(start) < time.Millisecond {
				time.Sleep(12 * time.Millisecond) // No compositor to wait for.
			}
			win("PostMessageW", s.w, frameMessage, 0, 0)
			if !<-s.goOn {
				break
			}
		}
	}
}

func (s *studio) rescale(dpi int) {
	s.scale = float32(dpi) / 96
	u := s.app.ui
	u.scale = s.scale
	u.type_.rescale(s.scale)
	u.scales = map[scaleKey]*picture{}
	s.canvas = canvas{}
}

// No caption and no border: Windows has nothing of its own to paint here.
const windowStyle = 0x820b0000 // A popup with a system menu, minimize and maximize.

func point(b uintptr) (float32, float32) {
	return float32(int16(b)) / window.scale, float32(int16(b>>16)) / window.scale
}
func pressed(key uintptr) bool { return win("GetKeyState", key)&0x8000 != 0 }

// edge finds the resize border under a point, or 0.
func (s *studio) edge(x, y, w, h int32) uintptr {
	if s.full || s.zoomed {
		return 0
	}
	n := int32(6 * s.scale)
	side := uintptr(0)
	if x < n {
		side = 1
	} else if x >= w-n {
		side = 2
	}
	switch {
	case y < n:
		return 12 + side
	case y >= h-n:
		return 15 + side
	case side != 0:
		return 9 + side
	}
	return 0
}

func (s *studio) edgeUnder() uintptr {
	var p [2]int32
	win("GetCursorPos", uintptr(unsafe.Pointer(&p)))
	return s.edge(p[0]-s.at.left, p[1]-s.at.top, s.at.right-s.at.left, s.at.bottom-s.at.top)
}

func studioProc(w, msg, a, b uintptr) uintptr {
	s := window
	if s == nil || s.app == nil || s.w == 0 {
		return win("DefWindowProcW", w, msg, a, b)
	}
	u := s.app.ui
	switch msg {
	case 0x14:
		return 1
	case 0x0f:
		win("ValidateRect", w, 0) // Windows keeps the pixels it was given.
		return 0
	case 0x47: // Moved, resized, shown or minimized, perhaps by Windows.
		if win("IsIconic", w) == 0 {
			var r rect
			win("GetWindowRect", w, uintptr(unsafe.Pointer(&r)))
			if r != s.at && !s.drawing {
				s.at = r
				s.render()
			}
		}
		if !s.drawing {
			s.castShadow()
		}
		return 0
	case 0x18:
		if a == 0 {
			win("ShowWindow", s.shade, 0)
		}
	case 0x112: // Alt+Space menu and taskbar.
		if c := a & 0xfff0; c == 0xf030 && !s.zoomed || c == 0xf120 && s.zoomed && win("IsIconic", w) == 0 {
			s.window("zoom")
			return 0
		}
	case 0x7e: // The screen's resolution changed.
		if s.zoomed {
			s.move(s.monitor().work)
		}
	case 0x2e0: // Moved to a screen with another scale.
		s.rescale(int(a & 0xffff))
		r := *(*rect)(unsafe.Pointer(b))
		if s.drag == 2 {
			var p [2]int32
			win("GetCursorPos", uintptr(unsafe.Pointer(&p)))
			x, y := p[0]-int32(s.grab[0]*s.scale), p[1]-int32(s.grab[1]*s.scale)
			r = rect{x, y, x + r.right - r.left, y + r.bottom - r.top}
		}
		s.move(r)
		return 0
	case 0x20:
		if b&0xffff == 1 {
			kind := arrowCursor
			if r := u.under(); r != nil {
				kind = r.cursor
			}
			p := &s.app.player
			if p.large && u.springs["theater"] != nil && u.springs["theater"].goal == 0 {
				win("SetCursor", 0)
				return 1
			}
			if e := s.edgeUnder(); e != 0 {
				kind = map[uintptr]int{10: 4, 11: 4, 12: 5, 15: 5, 13: 6, 17: 6, 14: 7, 16: 7}[e]
			}
			win("SetCursor", s.cursors[kind])
			return 1
		}
	case 0x200:
		if !s.tracking {
			track := struct {
				size, flags uint32
				w           uintptr
				hover       uint32
			}{size: 24, flags: 2, w: w}
			win("TrackMouseEvent", uintptr(unsafe.Pointer(&track)))
			s.tracking = true
		}
		if s.drag != 0 {
			s.pull()
			return 0
		}
		x, y := point(b)
		u.move(x, y)
		hot := ""
		if r := u.under(); r != nil {
			hot = r.id
		}
		if hot != u.hot || u.held != "" || s.app.player.large {
			s.wake()
		}
		return 0
	case 0x2a3:
		s.tracking = false
		u.leave()
		s.wake()
		return 0
	case 0x201, 0x203:
		win("SetCapture", w)
		x, y := point(b)
		e := s.edgeUnder()
		if e == 0 && !s.full && s.app.dragsWindow(x, y) {
			if msg == 0x203 {
				s.window("zoom")
				return 0
			}
			e = 2
		}
		if e != 0 {
			var p [2]int32
			win("GetCursorPos", uintptr(unsafe.Pointer(&p)))
			s.drag, s.from, s.grab = e, s.at, [2]float32{float32(p[0]), float32(p[1])}
			if e == 2 {
				s.grab = [2]float32{x, y}
			}
			return 0
		}
		u.down(x, y)
		s.wake()
		return 0
	case 0x215: // Something else took the pointer.
		s.drag = 0
		return 0
	case 0x202:
		if s.drag != 0 {
			s.drop()
			win("ReleaseCapture")
			return 0
		}
		x, y := point(b)
		win("ReleaseCapture")
		u.up(x, y)
		s.wake()
		return 0
	case 0x205:
		x, y := point(b)
		u.rightClick(x, y)
		s.wake()
		return 0
	case 0x20a:
		at := [2]int32{int32(int16(b)), int32(int16(b >> 16))}
		win("ScreenToClient", w, uintptr(unsafe.Pointer(&at)))
		by := float32(int16(a >> 16))
		u.wheel(float32(at[0])/s.scale, float32(at[1])/s.scale, -by*0.8, int(by)%120 != 0)
		s.wake()
		return 0
	case 0x100:
		s.app.keyDown(int(a), pressed(17), pressed(16))
		s.wake()
		return 0
	case 0x102:
		c := uint16(a)
		if utf16.IsSurrogate(rune(c)) {
			if s.high == 0 {
				s.high = c
			} else {
				u.typedRune(utf16.DecodeRune(rune(s.high), rune(c)))
				s.high = 0
			}
		} else if c >= 32 && c != 127 {
			u.typedRune(rune(c))
		}
		s.wake()
		return 0
	case 6:
		s.app.active = a&0xffff != 0
		if s.app.active {
			win("SetFocus", s.proxy)
		} else if s.app.menu != nil {
			s.app.closeMenu()
		}
		s.wake()
		return 0
	case 7:
		win("SetFocus", s.proxy)
		return 0
	case runMessage:
		s.lock.Lock()
		queue := s.queue
		s.queue = nil
		s.lock.Unlock()
		for _, f := range queue {
			f()
		}
		if len(queue) > 0 {
			s.wake()
		}
		return 0
	case frameMessage:
		now := time.Now()
		moving := u.advance(min(float32(now.Sub(s.last).Seconds()), 0.05))
		s.last = now
		again := s.render() || moving
		s.awake = again
		s.goOn <- again
		return 0
	case 0x113:
		if !s.modal && win("IsIconic", w) == 0 {
			s.app.tick()
			s.wake()
		}
		return 0
	case 0x1a: // Theme, animation or work area settings changed.
		s.stillness()
		s.app.dress()
		s.wake()
		return 0
	case 16:
		win("ShowWindow", w, 0) // Closing feels immediate, then playback winds down.
		s.app.close()
		win("DestroyWindow", w)
		return 0
	case 2:
		win("PostQuitMessage", 0)
		return 0
	}
	return win("DefWindowProcW", w, msg, a, b)
}

func (s *studio) stillness() {
	on := int32(1)
	win("SystemParametersInfoW", 0x1042, 0, uintptr(unsafe.Pointer(&on)), 0) // SPI_GETCLIENTAREAANIMATION
	s.app.ui.still = on == 0
}

func nativeStudio() {
	runtime.LockOSThread()
	defer func() {
		if e := recover(); e != nil {
			fmt.Fprintln(os.Stderr, e, "\n"+stack())
			ask("Studio had to close: "+fmt.Sprint(e), 16)
			os.Exit(2)
		}
	}()
	ole := syscall.NewLazyDLL("ole32.dll")
	if hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2); int32(hr) >= 0 {
		defer ole.NewProc("CoUninitialize").Call()
	}
	// The recorder process is untouched; only this window opts out of bitmap stretching.
	if p := proc(user, "SetProcessDpiAwarenessContext"); p.Find() != nil {
		win("SetProcessDPIAware")
	} else if r, _, _ := p.Call(^uintptr(3)); r == 0 { // Sharp on every screen.
		win("SetProcessDPIAware")
	}
	dc := win("GetDC", 0)
	dpi := max(int(paint("GetDeviceCaps", dc, 88)), 96) // LOGPIXELSX
	win("ReleaseDC", 0, dc)
	var work rect
	win("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	wide_, tall := int(work.right-work.left), int(work.bottom-work.top)
	if wide_ > 0 && tall > 0 { // Small screens at a high display scale would cut off the window.
		dpi = fitScale(dpi, wide_, tall)
	}
	s := &studio{in: json.NewDecoder(os.Stdin), out: json.NewEncoder(os.Stdout), wakeUp: make(chan bool, 1), goOn: make(chan bool, 1), scale: float32(dpi) / 96}
	window = s
	s.app = newApp(s, s.scale)
	for i, id := range []uintptr{32512, 32649, 32513, 32644, 32644, 32645, 32642, 32643} {
		s.cursors[i] = win("LoadCursorW", 0, id)
	}
	instance := sys("GetModuleHandleW", 0)
	name := wide(panelClass)
	wc := &winClass{instance: instance, proc: syscall.NewCallback(studioProc), cursor: s.cursors[0], name: uintptr(unsafe.Pointer(name)), icon: ownIcon(256), small: ownIcon(32), style: 8} // Double-clicks.
	wc.size = uint32(unsafe.Sizeof(*wc))
	if win("RegisterClassExW", uintptr(unsafe.Pointer(wc))) == 0 {
		panic("Windows refused the window class")
	}
	width, height := int(1060*s.scale), int(712*s.scale)
	if wide_ > 0 {
		width, height = min(width, wide_-16), min(height, tall-16)
	}
	x, y := int(work.left)+max((wide_-width)/2, 0), int(work.top)+max((tall-height)/2, 0)
	s.at = rect{int32(x), int32(y), int32(x + width), int32(y + height)}
	w := win("CreateWindowExW", 0xc0000, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wide("PlayItBack"))), windowStyle, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, instance, 0)
	if w == 0 {
		panic("Windows could not create the window")
	}
	s.w = w
	win("SendMessageW", w, 0x80, 1, wc.icon) // The taskbar asks the window first.
	win("SendMessageW", w, 0x80, 0, wc.small)
	s.proxy = win("CreateWindowExW", 0, uintptr(unsafe.Pointer(wide("STATIC"))), uintptr(unsafe.Pointer(wide("PlayItBack"))), 0x50000000, 0, 0, 0, 0, w, 0, instance, 0)
	// Layered, see-through to the mouse, not in the taskbar and never active.
	s.shade = win("CreateWindowExW", 0x080800a0, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 0, 0, 0, 0, instance, 0)
	s.stillness()
	go s.pace()
	s.render()
	win("SetTimer", w, 1, 1000, 0)
	win("ShowWindow", w, 5)
	win("SetForegroundWindow", w)
	win("SetFocus", s.proxy)
	win("UpdateWindow", w)
	m := new([8]uintptr)
	for {
		v := win("GetMessageW", uintptr(unsafe.Pointer(m)), 0, 0, 0)
		if int32(v) <= 0 {
			return
		}
		if t := uint32(m[1]); m[0] == s.proxy && t >= 0x100 && t <= 0x109 {
			m[0] = w // The proxy only holds focus. Its keys belong to the window.
		}
		win("TranslateMessage", uintptr(unsafe.Pointer(m)))
		win("DispatchMessageW", uintptr(unsafe.Pointer(m)))
	}
}

// ownIcon makes a window icon from the logo.
func ownIcon(size int) uintptr {
	data, n := iconImage(logoIcon, size)
	if n == 0 {
		return 0
	}
	return win("CreateIconFromResourceEx", uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, 0x30000, uintptr(min(size, n)), uintptr(min(size, n)), 0)
}
func stack() string { b := make([]byte, 16<<10); return string(b[:runtime.Stack(b, false)]) }
