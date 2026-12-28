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

// Drop-down lists keep native behavior. Only the closed face is drawn here,
// because Windows offers no dark classic combo box.
var comboOriginal uintptr
var comboHook = syscall.NewCallback(func(w, msg, a, b uintptr) uintptr {
	switch msg {
	case 0x14:
		return 1
	case 0x20a: // The wheel must not change a setting by accident.
		if win("SendMessageW", w, 0x157, 0, 0) == 0 {
			return 0
		}
	case 0x0f:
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
	scene, x0, y0 := d.behind(w)
	p := scene.image.crop(x0, y0, int(r.right), int(r.bottom))
	fieldGlass.scaled(d.dpi).pane(p, scene.image, p.x, p.y, p.w, p.h)
	if win("GetFocus") == w {
		focused(fieldGlass, d.dpi, p, scene.image)
	}
	p.put(dc, x0, y0)
	text := rect{r.left + int32(d.px(12)), r.top, r.right - int32(d.px(28)), r.bottom}
	color := uintptr(textColor)
	if win("IsWindowEnabled", w) == 0 {
		color = offColor
	}
	d.write(dc, text, getText(w), color, d.normal, 0x8824)
	// A stepped chevron avoids depending on an icon font.
	x, y := r.right-int32(d.px(17)), (r.top+r.bottom)/2-int32(d.px(2))
	for i := int32(0); i < int32(d.px(5)); i++ {
		half := int32(d.px(5)) - i
		fillArea(dc, rect{x - half, y + i, x + half, y + i + 1}, mutedColor)
	}
}

// rowBack draws the well behind a list row and a rounded selection.
func (d *desk) rowBack(item *drawItem) {
	r := item.bounds
	p := newPicture(0, 0, int(r.right-r.left), int(r.bottom-r.top))
	for i := 0; i < len(p.pix); i += 4 {
		p.pix[i], p.pix[i+1], p.pix[i+2] = wellColor>>16&255, wellColor>>8&255, wellColor&255
	}
	if item.itemState&1 != 0 {
		g := glass{radius: 10, bevel: 1, tint: chosenRow, fill: 1, rim: 0.7}.scaled(d.dpi)
		n := d.px(2)
		g.pane(p, p, n, n, p.w-2*n, p.h-2*n)
	}
	if item.itemState&0x210 == 16 {
		focused(fieldGlass, d.dpi, p, p)
	}
	p.put(item.dc, -int(r.left), -int(r.top))
}

// drawRow draws one line of a list or an open drop-down.
func (d *desk) drawRow(item *drawItem) {
	r, dc := item.bounds, item.dc
	if item.itemState&0x1000 != 0 { // The closed face belongs to drawCombo.
		return
	}
	get := uintptr(0x189)
	if item.kind == 3 {
		get = 0x148
	}
	d.rowBack(item)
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
	r.left += int32(d.px(12))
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
