package main

import (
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

const fieldColor = 0x2d2620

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
	border := uintptr(0x635344)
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
