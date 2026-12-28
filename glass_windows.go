package main

import (
	"fmt"
	"math"
	"syscall"
	"time"
	"unsafe"
)

const clipRow = 60

func (p *picture) header() [10]int32 {
	return [10]int32{40, int32(p.w), int32(-p.h), 32<<16 | 1, 0, int32(len(p.pix))}
}

// put copies pixels to a device context whose origin is at ox, oy in the window.
func (p *picture) put(dc uintptr, ox, oy int) {
	if p.w <= 0 || p.h <= 0 {
		return
	}
	h := p.header()
	gdi.NewProc("SetDIBitsToDevice").Call(dc, uintptr(p.x-ox), uintptr(p.y-oy), uintptr(p.w), uintptr(p.h), 0, 0, 0, uintptr(p.h), uintptr(unsafe.Pointer(&p.pix[0])), uintptr(unsafe.Pointer(&h[0])), 0)
}

// brush paints the scene behind static text, so labels need no background of their own.
func (p *picture) brush() uintptr {
	h := p.header()
	dc := win("GetDC", 0)
	bitmap, _, _ := gdi.NewProc("CreateDIBitmap").Call(dc, uintptr(unsafe.Pointer(&h[0])), 4, uintptr(unsafe.Pointer(&p.pix[0])), uintptr(unsafe.Pointer(&h[0])), 0)
	win("ReleaseDC", 0, dc)
	b := paint("CreatePatternBrush", bitmap)
	paint("DeleteObject", bitmap)
	return b
}

// scene is one finished window background.
type scene struct {
	image *picture
	brush uintptr
}

func (s *scene) set(p *picture) {
	if s.brush != 0 {
		paint("DeleteObject", s.brush)
	}
	s.image, s.brush = p, p.brush()
}

// drawScene rebuilds the background only when the visible surfaces change.
func (d *desk) drawScene() {
	list := d.surfaces()
	key := fmt.Sprint(list)
	if key == d.sceneKey {
		return
	}
	d.sceneKey = key
	w, h := d.px(pageWidth), d.px(pageHeight)
	if d.back == nil {
		d.back = backdrop(w, h)
	}
	page := d.back.crop(0, 0, w, h)
	for _, s := range list {
		g := cardGlass
		if s.well {
			g = wellGlass
		}
		g.scaled(d.dpi).pane(page, d.back, d.px(s.x), d.px(s.y), d.px(s.w), d.px(s.h))
	}
	d.page.set(page)
	if d.w != 0 {
		win("InvalidateRect", d.w, 0, 1)
	}
}

// behind returns the scene under a control and the control's place in it.
func (d *desk) behind(w uintptr) (*scene, int, int) {
	parent := win("GetParent", w)
	var at [2]int32
	win("MapWindowPoints", w, parent, uintptr(unsafe.Pointer(&at)), 1)
	if d.sheet != nil && parent == d.sheet.w {
		return &d.sheet.scene, int(at[0]), int(at[1])
	}
	return &d.page, int(at[0]), int(at[1])
}

// Focus is a mint outline that follows the control's shape.
func focused(g glass, dpi int, p, src *picture) {
	k := float32(dpi) / 96
	ring := g
	ring.tint, ring.fill, ring.rim, ring.bend = mint, 1, 0, 0
	ring.radius *= k
	n := max(int(2*k), 2)
	inner := p.crop(p.x, p.y, p.w, p.h)
	ring.pane(p, src, p.x, p.y, p.w, p.h)
	for y := n; y < p.h-n; y++ {
		for x := n; x < p.w-n; x++ {
			// Keep the original picture inside a slightly smaller shape.
			if insideShape(x, y, p.w, p.h, n, ring.radius) {
				copy(p.pix[(y*p.w+x)*4:], inner.pix[(y*p.w+x)*4:(y*p.w+x)*4+4])
			}
		}
	}
}
func insideShape(x, y, w, h, n int, radius float32) bool {
	hw, hh := float32(w)/2-float32(n), float32(h)/2-float32(n)
	r := max(min(radius-float32(n), hw, hh), 0)
	dx, dy := float32(x)+0.5-float32(w)/2, float32(y)+0.5-float32(h)/2
	ax, ay := max(dx, -dx)-(hw-r), max(dy, -dy)-(hh-r)
	if ax > 0 && ay > 0 {
		return ax*ax+ay*ay <= r*r
	}
	return ax <= r && ay <= r
}

func (d *desk) drawButton(item *drawItem) {
	id, r, dc := int(item.id), item.bounds, item.dc
	state := item.itemState
	hot, down, off := item.window == d.hot, state&1 != 0, state&4 != 0
	s, x, y := d.behind(item.window)
	p := s.image.crop(x, y, int(r.right), int(r.bottom))
	if id == 90 || id == 81 || id == 82 {
		d.drawSwitch(item, p, s.image)
		return
	}
	nav := id >= 10 && id < 14
	part := id >= 180 && id < 184
	chosen := nav && id == d.nav+10 || part && id == 180+d.part || id != 0 && id == d.clipPanel || id >= 160 && id < 163 && id-160 == d.preset()
	// One filled button per page: the thing most people came to do.
	primary := id == 40 || id == 62 || id == 75 || id == 121 || id == 173 || id == 6 || id == 1
	fg, font, flags := uintptr(textColor), d.normal, uintptr(0x825)
	heat := d.warmth(item.window, hot)
	g := glass{radius: buttonGlass.radius, tint: 0xffffff}
	switch {
	case off:
		g, fg = quietGlass, offColor
	case down:
		g = pressedGlass
	case primary:
		g, fg, font = blend(mintGlass, mintHotGlass, heat), inkColor, d.bold
	case chosen:
		g, font = chosenGlass, d.bold
	case nav || part:
		fg = mutedColor
		if hot {
			fg = textColor
		}
		g = blend(g, hoverGlass, heat)
	default:
		g = blend(buttonGlass, hoverGlass, heat)
	}
	if off && (id == 14 || id == 15) {
		fg = textColor
	}
	if g.fill > 0 {
		g.scaled(d.dpi).pane(p, s.image, p.x, p.y, p.w, p.h)
	}
	if state&0x210 == 16 { // Focused, and moving by keyboard.
		focused(buttonGlass, d.dpi, p, s.image)
	}
	p.put(dc, x, y)
	if nav {
		r.left += int32(d.px(18))
		flags = 0x824
	}
	if id == 14 || id == 15 {
		d.drawSign(dc, r, id == 15)
		return
	}
	d.write(dc, r, getText(item.window), fg, font, flags)
}

// warmth is how far a button is into its hover, 0 to 1.
func (d *desk) warmth(w uintptr, hot bool) float64 {
	goal := 0.0
	if hot {
		goal = 1
	}
	if d.motion.still || d.motion.heat == nil || d.sheet != nil && d.sheet.w == win("GetParent", w) {
		return goal
	}
	at := d.motion.heat[w]
	if at != goal {
		d.motion.heat[w] = at
		d.move()
	}
	return at
}

// drawSign draws the minimize line or the close cross.
func (d *desk) drawSign(dc uintptr, r rect, cross bool) {
	pen := paint("CreatePen", 0, uintptr(max(d.px(2), 1)), textColor)
	old := paint("SelectObject", dc, pen)
	x, y, n := uintptr(r.right/2), uintptr(r.bottom/2), uintptr(d.px(5))
	line := func(a, b, c, e uintptr) {
		paint("MoveToEx", dc, a, b, 0)
		paint("LineTo", dc, c, e)
	}
	if cross {
		line(x-n, y-n, x+n+1, y+n+1)
		line(x+n, y-n, x-n-1, y+n+1)
	} else {
		line(x-n, y, x+n+1, y)
	}
	paint("SelectObject", dc, old)
	paint("DeleteObject", pen)
}

// shapeWindow rounds the frameless window. Windows 11 does it smoothly itself.
func (d *desk) shapeWindow(w, h int) {
	win("SetWindowPos", d.w, 0, 0, 0, 0, 0, 0x37) // Apply the frameless size.
	round := int32(2)
	if p := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute"); p.Find() == nil {
		if v, _, _ := p.Call(d.w, 33, uintptr(unsafe.Pointer(&round)), 4); int32(v) >= 0 {
			return
		}
	}
	n := uintptr(d.px(20))
	win("SetWindowRgn", d.w, paint("CreateRoundRectRgn", 0, 0, uintptr(w+1), uintptr(h+1), n, n), 1)
}

// A switch shows its state by position and color. Its text is for screen readers.
func (d *desk) drawSwitch(item *drawItem, p, src *picture) {
	on, at := d.switchOn(item.id), 0.0
	if on {
		at = 1
	}
	if m := &d.motion; !m.still {
		if was, seen := m.knob[item.window]; !seen {
			m.knob[item.window] = at
		} else if was != at {
			at = was
			d.move()
		}
	}
	g, knob := fieldGlass, glass{radius: 20, bevel: 6, tint: 0xf4f2f0, fill: 0.94, rim: 1, shadow: 3}
	g.radius = 20
	if at > 0.5 {
		g = mintGlass
	} else if item.window == d.hot {
		g = hoverGlass
	}
	top := d.px(5)
	h := p.h - 2*top
	g.scaled(d.dpi).pane(p, src, p.x, p.y+top, p.w, h)
	gap := d.px(3)
	x, w := p.x+gap, h-2*gap+d.px(6)
	x += int(float64(p.w-2*gap-w) * at)
	knob.scaled(d.dpi).pane(p, src, x, p.y+top+gap, w, h-2*gap)
	if item.itemState&0x210 == 16 {
		focused(buttonGlass, d.dpi, p, src)
	}
	p.put(item.dc, p.x, p.y)
}

// tube draws a filled track: the replay buffer, the seek bar and the volume.
func (d *desk) tube(p, src *picture, x, y, w, h int, part float64) {
	track := glass{radius: 20, tint: 0x0c0a08, fill: 0.72, rim: 0.7}.scaled(d.dpi)
	track.pane(p, src, x, y, w, h)
	if fill := int(float64(w) * min(max(part, 0), 1)); fill > 0 {
		g := glass{radius: 20, bevel: 5, tint: mint, fill: 1, rim: 0.9}.scaled(d.dpi)
		g.pane(p, src, x, y, max(fill, h), h)
	}
}
func (d *desk) drawMeter(item *drawItem) {
	s, x, y := d.behind(item.window)
	p := s.image.crop(x, y, int(item.bounds.right), int(item.bounds.bottom))
	part := 0.0
	if n := d.current.Config.Seconds; n > 0 {
		part = float64(d.current.Seconds) / float64(n)
	}
	d.tube(p, s.image, p.x, p.y+d.px(2), p.w, p.h-d.px(4), part)
	if d.justSaved() { // A band of light runs along the footage that was just saved.
		at := time.Since(d.motion.saved).Seconds() / 0.9
		for i := 0; i < len(p.pix); i += 4 {
			along := float64(i/4%p.w) / (float64(p.w) * max(part, 0.05))
			if away := math.Abs(along - at*1.3); away < 0.22 && along < 1 && p.pix[i+1] > 120 {
				k := (1 - away/0.22) * 0.8
				for c := 0; c < 3; c++ {
					p.pix[i+c] += byte(float64(255-p.pix[i+c]) * k)
				}
			}
		}
	}
	p.put(item.dc, x, y)
}

// Sliders keep native keyboard and mouse behavior. Only their picture changes.
var sliderOriginal uintptr
var sliderHook = syscall.NewCallback(func(w, msg, a, b uintptr) uintptr {
	switch msg {
	case 0x14:
		return 1
	case 0x0f:
		var p paintInfo
		dc := win("BeginPaint", w, uintptr(unsafe.Pointer(&p)))
		windowUI.drawSlider(w, dc)
		win("EndPaint", w, uintptr(unsafe.Pointer(&p)))
		return 0
	}
	r := win("CallWindowProcW", sliderOriginal, w, msg, a, b)
	switch msg {
	case 0x07, 0x08, 0x0a, 0x100, 0x201, 0x202:
		win("InvalidateRect", w, 0, 0)
	case 0x200:
		if a&1 != 0 {
			win("InvalidateRect", w, 0, 0)
		}
	}
	return r
})

func (d *desk) slider(t, id, x, y, w int) {
	v := d.add(t, id, "msctls_trackbar32", "", 0x10010, x, y, w, 28, 0)
	old := win("SetWindowLongPtrW", v, ^uintptr(3), sliderHook)
	if sliderOriginal == 0 {
		sliderOriginal = old
	}
}
func (d *desk) drawSlider(w, dc uintptr) {
	var r, thumb, channel rect
	win("GetClientRect", w, uintptr(unsafe.Pointer(&r)))
	send(w, 0x419, 0, uintptr(unsafe.Pointer(&thumb)))
	send(w, 0x41a, 0, uintptr(unsafe.Pointer(&channel)))
	s, x, y := d.behind(w)
	p := s.image.crop(x, y, int(r.right), int(r.bottom))
	line := d.px(6)
	middle := p.y + p.h/2
	at := int(thumb.left+thumb.right) / 2
	from, wide := int(channel.left), int(channel.right-channel.left)
	on := win("IsWindowEnabled", w) != 0
	part := 0.0
	if wide > 0 && on {
		part = float64(at-from) / float64(wide)
	}
	d.tube(p, s.image, p.x+from, middle-line/2, wide, line, part)
	if on {
		size := d.px(18)
		knob := glass{radius: 20, bevel: 6, tint: 0xf4f2f0, fill: 0.95, rim: 1, shadow: 3}.scaled(d.dpi)
		knob.pane(p, s.image, min(max(p.x+at-size/2, p.x+2), p.x+p.w-size-2), middle-size/2, size, size)
	}
	if win("GetFocus") == w && send(w, 0x129, 0, 0)&1 == 0 {
		focused(buttonGlass, d.dpi, p, s.image)
	}
	p.put(dc, x, y)
}

// sheet is a dialog in the same style as the window.
type sheet struct {
	w      uintptr
	scene  scene
	answer int
}

const sheetClass = "Replay150.Sheet"

// dialog shows a message. Flag 4 asks a question and returns true for yes.
func (d *desk) dialog(s string, flags uintptr) bool {
	const wideness, pad = 440, 28
	if d.sheet != nil {
		return false
	}
	width := d.px(wideness)
	area := rect{0, 0, int32(d.px(wideness - 2*pad)), 0}
	dc := win("GetDC", d.w)
	old := paint("SelectObject", dc, d.normal)
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(s))), ^uintptr(0), uintptr(unsafe.Pointer(&area)), 0xc10) // Measure with word wrap.
	paint("SelectObject", dc, old)
	win("ReleaseDC", d.w, dc)
	text := int(area.bottom)*96/d.dpi + 8
	tall := pad + text + 22 + 38 + pad
	height := d.px(tall)
	var owner rect
	win("GetWindowRect", d.w, uintptr(unsafe.Pointer(&owner)))
	v := &sheet{}
	x, y := (int(owner.left+owner.right)-width)/2, (int(owner.top+owner.bottom)-height)/2
	image := backdrop(width, height)
	base := image.crop(0, 0, width, height)
	g := cardGlass
	g.shadow, g.radius = 0, 8 // Windows rounds the corners of the window itself.
	g.scaled(d.dpi).pane(image, base, 0, 0, width, height)
	v.scene.set(image)
	defer func() { paint("DeleteObject", v.scene.brush) }()
	d.sheet = v
	defer func() { d.sheet = nil }()
	w, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide(sheetClass))), uintptr(unsafe.Pointer(wide("Replay150 Studio"))), 0x82000000, uintptr(x), uintptr(y), uintptr(width), uintptr(height), d.w, 0, d.instance, 0)
	if w == 0 {
		r, _, _ := user.NewProc("MessageBoxW").Call(d.w, uintptr(unsafe.Pointer(wide(s))), uintptr(unsafe.Pointer(wide("Replay150 Studio"))), flags)
		return r == 6
	}
	v.w = w
	round := int32(2)
	if p := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute"); p.Find() == nil {
		p.Call(w, 33, uintptr(unsafe.Pointer(&round)), 4)
	}
	child := func(class, title string, style uintptr, id, x, y, wd, h int) uintptr {
		c, _, _ := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(title))), 0x50000000|style, uintptr(d.px(x)), uintptr(d.px(y)), uintptr(d.px(wd)), uintptr(d.px(h)), w, uintptr(id), d.instance, 0)
		send(c, 0x30, d.normal, 0)
		return c
	}
	child("STATIC", s, 0x80, 0, pad, pad, wideness-2*pad, text)
	line := pad + text + 22
	var created []uintptr
	var focus uintptr
	if flags&4 != 0 {
		created = append(created, child("BUTTON", "Continue", 0x1000b, 6, wideness-pad-252, line, 120, 38), child("BUTTON", "Cancel", 0x1000b, 2, wideness-pad-120, line, 120, 38))
		focus = created[1]
	} else {
		created = append(created, child("BUTTON", "OK", 0x1000b, 1, wideness-pad-120, line, 120, 38))
		focus = created[0]
	}
	for _, b := range created {
		d.buttons[b] = true
	}
	back := win("GetFocus")
	win("ReleaseCapture")
	win("EnableWindow", d.w, 0)
	win("ShowWindow", w, 5)
	send(w, 0x127, 3, 0)
	win("SetForegroundWindow", w)
	win("SetFocus", focus)
	var m [8]uintptr
	for v.answer == 0 {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			win("PostQuitMessage", m[2])
			break
		}
		d.dispatch(w, &m)
	}
	win("EnableWindow", d.w, 1) // Before closing, so Windows keeps this app in front.
	win("DestroyWindow", w)
	win("SetForegroundWindow", d.w)
	if back != 0 {
		win("SetFocus", back)
	}
	for _, b := range created {
		delete(d.buttons, b)
	}
	d.hot = 0
	return v.answer == 6
}

// dispatch adds the Enter key for owner-drawn buttons, which Windows leaves out.
func (d *desk) dispatch(w uintptr, m *[8]uintptr) {
	d.track(m[0], uint32(m[1]))
	if uint32(m[1]) == 0x100 && m[2] == 13 && d.buttons[m[0]] {
		send(m[0], 0xf5, 0, 0)
		return
	}
	if uint32(m[1]) == 0x100 && d.shortcut(m[0], m[2]) {
		return
	}
	if hit, _, _ := user.NewProc("IsDialogMessageW").Call(w, uintptr(unsafe.Pointer(m))); hit == 0 {
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(m)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(m)))
	}
}

func sheetProc(w, msg, a, b uintptr) uintptr {
	d := windowUI
	if d == nil || d.sheet == nil {
		return win("DefWindowProcW", w, msg, a, b)
	}
	switch msg {
	case 0x14:
		d.sheet.scene.image.put(a, 0, 0)
		return 1
	case 0x138:
		return d.clear(a, b, textColor)
	case 0x2b:
		if b != 0 {
			d.drawButton((*drawItem)(unsafe.Pointer(b)))
			return 1
		}
	case 0x111:
		if a>>16 == 0 && a&0xffff != 0 {
			d.sheet.answer = int(a & 0xffff)
		}
		return 0
	case 16:
		d.sheet.answer = 2
		return 0
	}
	return win("DefWindowProcW", w, msg, a, b)
}

// clear gives a text control the scene behind it as its background.
func (d *desk) clear(dc, w, color uintptr) uintptr {
	s, x, y := d.behind(w)
	paint("SetTextColor", dc, color)
	paint("SetBkMode", dc, 1)
	paint("SetBrushOrgEx", dc, uintptr(-x), uintptr(-y), 0)
	return s.brush
}

// darkScroll asks Windows for dark scroll bars. Without it they stay light.
func darkScroll(w uintptr) {
	ux := syscall.NewLazyDLL("uxtheme.dll")
	if ux.Load() != nil {
		return
	}
	if p := ux.NewProc("SetWindowTheme"); p.Find() == nil {
		p.Call(w, uintptr(unsafe.Pointer(wide("DarkMode_Explorer"))), 0)
	}
}
