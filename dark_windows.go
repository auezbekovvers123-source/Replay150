package main

import (
	"strings"
	"syscall"
	"unsafe"
)

type paintInfo struct {
	dc       uintptr
	erase    int32
	area     rect
	restore  int32
	update   int32
	reserved [32]byte
}

const (
	fieldColor  = 0x2d2620
	railColor   = 0x1a1612
	raised      = 0x39312a
	raisedHot   = 0x4a4037
	pressed     = 0x635344
	mintHot     = 0xd0f5d5
	chosenRow   = 0x493c2e
	fieldBorder = 0x85776b // At least 3:1 against the page and the field.
	railWidth   = 192
)

// Drop-down lists keep native behavior. Only the closed face is drawn here,
// because Windows offers no dark classic combo box.
var comboOriginal uintptr
var comboHook = syscall.NewCallback(func(w, msg, a, b uintptr) uintptr {
	if msg == 0x0f {
		var p paintInfo
		dc := win("BeginPaint", w, uintptr(unsafe.Pointer(&p)))
		windowUI.drawCombo(w, dc)
		win("EndPaint", w, uintptr(unsafe.Pointer(&p)))
		return 0
	}
	r := win("CallWindowProcW", comboOriginal, w, msg, a, b)
	switch msg {
	case 0x07, 0x08, 0x0a, 0x14e, 0x14f, 0x100, 0x101, 0x201, 0x202, 0x20a, 0x215:
		// These can draw the native face directly.
		win("InvalidateRect", w, 0, 0)
	}
	return r
})

func darkCombo(w uintptr) {
	old := win("SetWindowLongPtrW", w, ^uintptr(3), comboHook) // GWLP_WNDPROC
	if comboOriginal == 0 {
		comboOriginal = old
	}
}
func darkTitle(w uintptr) {
	on := int32(1)
	p := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	if p.Find() == nil {
		p.Call(w, 20, uintptr(unsafe.Pointer(&on)), 4)
	}
}
func (d *desk) write(dc uintptr, r rect, s string, color, font, flags uintptr) {
	old := paint("SelectObject", dc, font)
	paint("SetTextColor", dc, color)
	paint("SetBkMode", dc, 1)
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	paint("SelectObject", dc, old)
}
func (d *desk) drawCombo(w, dc uintptr) {
	var r rect
	win("GetClientRect", w, uintptr(unsafe.Pointer(&r)))
	focused := win("GetFocus") == w
	border := uintptr(fieldBorder)
	if focused {
		border = mint
	}
	fillArea(dc, r, border)
	one := int32(d.px(1))
	fillArea(dc, rect{r.left + one, r.top + one, r.right - one, r.bottom - one}, fieldColor)
	text := rect{r.left + int32(d.px(8)), r.top, r.right - int32(d.px(26)), r.bottom}
	color := uintptr(textColor)
	if win("IsWindowEnabled", w) == 0 {
		color = 0x6d645c
	}
	d.write(dc, text, getText(w), color, d.normal, 0x8824)
	// A stepped chevron avoids depending on an icon font.
	x, y := r.right-int32(d.px(15)), (r.top+r.bottom)/2-int32(d.px(2))
	for i := int32(0); i < int32(d.px(5)); i++ {
		half := int32(d.px(5)) - i
		fillArea(dc, rect{x - half, y + i, x + half, y + i + 1}, mutedColor)
	}
}
func (d *desk) frame(dc uintptr, r rect, color uintptr, n int32) {
	fillArea(dc, rect{r.left, r.top, r.right, r.top + n}, color)
	fillArea(dc, rect{r.left, r.bottom - n, r.right, r.bottom}, color)
	fillArea(dc, rect{r.left, r.top, r.left + n, r.bottom}, color)
	fillArea(dc, rect{r.right - n, r.top, r.right, r.bottom}, color)
}

// drawRow draws one line of a list or an open drop-down.
func (d *desk) drawRow(item *drawItem) {
	r, dc := item.bounds, item.dc
	if item.itemState&0x1000 != 0 { // The closed face belongs to drawCombo.
		return
	}
	bg, get := uintptr(railColor), uintptr(0x189)
	if item.kind == 3 {
		bg, get = fieldColor, 0x148
	}
	if item.itemState&1 != 0 {
		bg = chosenRow
	}
	fillArea(dc, r, bg)
	if item.action == ^uint32(0) {
		return
	}
	size := int32(send(item.window, get+1, uintptr(item.action), 0))
	if size <= 0 {
		return
	}
	buffer := make([]uint16, size+1)
	send(item.window, get, uintptr(item.action), uintptr(unsafe.Pointer(&buffer[0])))
	name, path, _ := strings.Cut(syscall.UTF16ToString(buffer), "\t")
	r.left += int32(d.px(8))
	d.write(dc, r, name, textColor, d.normal, 0x8824)
	if path != "" {
		r.left += int32(d.px(190))
		r.right -= int32(d.px(8))
		d.write(dc, r, path, mutedColor, d.normal, 0x4824) // Shorten in the middle of the path.
	}
}

// track repaints only the buttons the pointer enters and leaves. Leaving the
// window itself is caught by unhover, which costs less than leave tracking.
func (d *desk) track(w uintptr, msg uint32) {
	if msg != 0x200 {
		return
	}
	if !d.buttons[w] {
		w = 0
	}
	if w == d.hot {
		return
	}
	for _, b := range []uintptr{d.hot, w} {
		if b != 0 {
			win("InvalidateRect", b, 0, 0)
		}
	}
	d.hot = w
}

// unhover runs on the existing one-second timer.
func (d *desk) unhover() {
	if d.hot == 0 {
		return
	}
	var at [2]int32
	win("GetCursorPos", uintptr(unsafe.Pointer(&at)))
	if win("WindowFromPoint", *(*uintptr)(unsafe.Pointer(&at))) != d.hot {
		d.track(0, 0x200)
	}
}
