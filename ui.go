package main

import (
	"math"
	"strings"
	"time"
)

// box is a rectangle in points. One point is one pixel at 100%.
type box struct{ x, y, w, h float32 }

func (b box) has(x, y float32) bool { return x >= b.x && y >= b.y && x < b.x+b.w && y < b.y+b.h }
func (b box) inset(dx, dy float32) box {
	return box{b.x + dx, b.y + dy, b.w - 2*dx, b.h - 2*dy}
}
func (b box) cut(c box) box {
	x, y := max(b.x, c.x), max(b.y, c.y)
	return box{x, y, max(min(b.x+b.w, c.x+c.w)-x, 0), max(min(b.y+b.h, c.y+c.h)-y, 0)}
}

const (
	arrowCursor = iota
	handCursor
	textCursor
	resizeCursor
)

// region is something the pointer or keyboard can use. The last one under the pointer wins.
type region struct {
	id      string
	at      box // Where it can be clicked, after clipping.
	whole   box // Its full size, for focus and scrolling.
	click   func()
	double  func()
	right   func()
	press   func(x, y float32)
	drag    func(x, y float32)
	release func()
	key     func(k int, ctrl, shift bool) bool
	typed   func(r rune)
	scroll  func(by float32, smooth bool)
	cursor  int
	focus   bool
	name    string // For screen readers.
	reveal  func() // Scrolls it into view.
	round   float32
}

type spring struct {
	at, speed, goal float32
	quick           float32 // Seconds the movement takes.
}

func (s *spring) step(dt float32) bool {
	if s.at == s.goal && s.speed == 0 {
		return false
	}
	w := 2 * float32(math.Pi) / s.quick
	d := s.at - s.goal
	k := (s.speed + w*d) * dt
	e := float32(math.Exp(float64(-w * dt)))
	s.at = s.goal + (d+k)*e
	s.speed = (s.speed - w*k) * e
	if d = s.at - s.goal; d < 0.002 && d > -0.002 && s.speed < 0.05 && s.speed > -0.05 {
		s.at, s.speed = s.goal, 0
	}
	return s.at != s.goal || s.speed != 0
}

// ui is a small immediate-mode toolkit: every frame describes the whole window.
type ui struct {
	type_   *typesetter
	theme   *theme
	scale   float32
	w, h    float32
	ops     []op
	clip    box
	alpha   float32
	dx, dy  float32
	regions []region
	springs map[string]*spring
	seen    map[string]bool
	still   bool // Windows has animations turned off.

	x, y           float32 // Pointer.
	inside         bool
	hot, held, aim string // Under the pointer, pressed, and focused.
	keys           bool   // The keyboard was used last, so focus is visible.
	aimRegion      region
	lastMove       time.Time
	lastPress      string
	lastTime       time.Time
	scales         map[scaleKey]*picture
	focusFirst     string // Gets focus when it first appears.
	announced      string
}
type scaleKey struct {
	p    *picture
	w, h int
}

func newUI(scale float32) *ui {
	return &ui{type_: newTypesetter(scale), theme: &darkTheme, scale: scale, springs: map[string]*spring{}, scales: map[scaleKey]*picture{}, alpha: 1}
}

// begin starts a frame.
func (u *ui) begin(w, h float32) {
	u.w, u.h, u.ops, u.regions = w, h, u.ops[:0], u.regions[:0]
	u.clip, u.alpha, u.dx, u.dy = box{0, 0, w, h}, 1, 0, 0
	u.seen = map[string]bool{}
}

// end settles hover and focus for what is on screen now. True asks for one more frame.
func (u *ui) end() bool {
	for id := range u.springs { // Forget movements that are no longer drawn.
		if !u.seen[id] {
			delete(u.springs, id)
		}
	}
	if len(u.scales) > 160 {
		u.scales = map[scaleKey]*picture{}
	}
	old, oldAim := u.hot, u.aim
	u.hot = ""
	if r := u.under(); r != nil {
		u.hot = r.id
	}
	found := false
	for _, r := range u.regions {
		if u.focusFirst != "" && r.id == u.focusFirst {
			u.aim, u.focusFirst = r.id, ""
		}
	}
	for _, r := range u.regions {
		if r.id == u.aim && r.focus {
			u.aimRegion, found = r, true
		}
	}
	if !found {
		u.aim, u.aimRegion = "", region{}
	}
	return old != u.hot || oldAim != u.aim
}

func (u *ui) under() *region {
	if !u.inside {
		return nil
	}
	for i := len(u.regions) - 1; i >= 0; i-- {
		if u.regions[i].at.has(u.x, u.y) {
			return &u.regions[i]
		}
	}
	return nil
}
func (u *ui) find(id string) *region {
	for i := len(u.regions) - 1; i >= 0 && id != ""; i-- {
		if u.regions[i].id == id {
			return &u.regions[i]
		}
	}
	return nil
}

// advance moves every spring. True means something is still moving.
func (u *ui) advance(dt float32) bool {
	busy := false
	for _, s := range u.springs {
		if u.still {
			s.at, s.speed = s.goal, 0
		} else if s.step(dt) {
			busy = true
		}
	}
	return busy
}
func (u *ui) spring(id string, goal, quick float32) float32 {
	u.seen[id] = true
	s := u.springs[id]
	if s == nil {
		s = &spring{at: goal, goal: goal, quick: quick}
		u.springs[id] = s
	}
	s.goal, s.quick = goal, quick
	if u.still {
		s.at, s.speed = goal, 0
	}
	return s.at
}

// enter is a spring that begins at from the first time it is used.
func (u *ui) enter(id string, from, goal, quick float32) float32 {
	if u.springs[id] == nil && !u.still {
		u.springs[id] = &spring{at: from, goal: goal, quick: quick}
	}
	return u.spring(id, goal, quick)
}
func on(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// Input.

func (u *ui) move(x, y float32) {
	if x != u.x || y != u.y {
		u.lastMove = time.Now()
	}
	u.x, u.y, u.inside = x, y, true
	if r := u.find(u.held); r != nil && r.drag != nil {
		r.drag(x, y)
	}
}
func (u *ui) leave() { u.inside = false }
func (u *ui) down(x, y float32) {
	u.x, u.y, u.inside, u.keys = x, y, true, false
	r := u.under()
	if r == nil {
		u.held, u.aim = "", ""
		return
	}
	u.held = r.id
	if r.focus {
		u.aim, u.aimRegion = r.id, *r
	}
	if r.press != nil {
		r.press(x, y)
	}
	if r.double != nil {
		if u.lastPress == r.id && time.Since(u.lastTime) < 450*time.Millisecond {
			u.lastPress, u.held = "", ""
			r.double()
			return
		}
		u.lastPress, u.lastTime = r.id, time.Now()
	}
}
func (u *ui) up(x, y float32) {
	u.x, u.y = x, y
	id := u.held
	u.held = ""
	r := u.find(id)
	if r == nil {
		return
	}
	if r.release != nil {
		r.release()
	}
	if h := u.under(); h != nil && h.id == id && r.click != nil {
		r.click()
	}
}
func (u *ui) rightClick(x, y float32) {
	u.x, u.y, u.inside = x, y, true
	if r := u.under(); r != nil && r.right != nil {
		r.right()
	}
}
func (u *ui) wheel(x, y, by float32, smooth bool) {
	u.x, u.y, u.inside = x, y, true
	for i := len(u.regions) - 1; i >= 0; i-- {
		if r := &u.regions[i]; r.scroll != nil && r.at.has(x, y) {
			r.scroll(by, smooth)
			return
		}
	}
}

// Keys use Windows virtual key codes.
const (
	keyBack, keyTab, keyEnter, keyEscape, keySpace = 8, 9, 13, 27, 32
	keyPageUp, keyPageDown, keyEnd, keyHome        = 33, 34, 35, 36
	keyLeft, keyUp, keyRight, keyDown, keyDelete   = 37, 38, 39, 40, 46
	keyF2, keyComma                                = 113, 0xbc
)

// press handles focus, activation and the focused control's own keys.
func (u *ui) keyDown(k int, ctrl, shift bool) bool {
	r := u.find(u.aim)
	if r != nil && r.key != nil && r.key(k, ctrl, shift) {
		u.keys = true
		return true
	}
	switch k {
	case keyTab:
		u.next(shift)
		return true
	case keyEnter, keySpace:
		if r != nil && u.keys && r.typed == nil {
			if r.click != nil {
				r.click()
			} else if r.double != nil {
				r.double()
			}
			return true
		}
	case keyLeft, keyRight, keyUp, keyDown:
		if r != nil && u.keys && r.typed == nil {
			return u.toward(k)
		}
	}
	return false
}
func (u *ui) focusOn(r region) {
	u.keys, u.aim, u.aimRegion = true, r.id, r
	if r.reveal != nil {
		r.reveal()
	}
}
func (u *ui) next(back bool) {
	var list []region
	at := -1
	for _, r := range u.regions {
		if r.focus {
			if r.id == u.aim {
				at = len(list)
			}
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return
	}
	if back {
		at--
		if at < 0 {
			at = len(list) - 1
		}
	} else {
		at = (at + 1) % len(list)
	}
	u.focusOn(list[at])
}

// toward moves focus to the nearest control in one direction.
func (u *ui) toward(k int) bool {
	from := u.aimRegion.whole
	fx, fy := from.x+from.w/2, from.y+from.h/2
	best, found := float32(1e9), -1
	for i, r := range u.regions {
		if !r.focus || r.id == u.aim {
			continue
		}
		dx, dy := r.whole.x+r.whole.w/2-fx, r.whole.y+r.whole.h/2-fy
		var along, side float32
		switch k {
		case keyLeft:
			along, side = -dx, dy
		case keyRight:
			along, side = dx, dy
		case keyUp:
			along, side = -dy, dx
		default:
			along, side = dy, dx
		}
		if along < 4 || (k == keyLeft || k == keyRight) && max(side, -side) > from.h {
			continue
		}
		if v := along + 2*max(side, -side); v < best {
			best, found = v, i
		}
	}
	if found < 0 {
		return false
	}
	u.focusOn(u.regions[found])
	return true
}
func (u *ui) typedRune(c rune) bool {
	if r := u.find(u.aim); r != nil && r.typed != nil {
		r.typed(c)
		return true
	}
	return false
}
func (u *ui) typing() bool { r := u.find(u.aim); return r != nil && r.typed != nil }

// add registers a region at the current offset and clip.
func (u *ui) add(r region) {
	r.at.x += u.dx
	r.at.y += u.dy
	r.whole = r.at
	r.at = r.at.cut(u.clip)
	if u.keys && r.focus && r.id == u.aim {
		b := r.whole
		n := r.round
		if n == 0 {
			n = 8
		}
		dx, dy := u.dx, u.dy
		u.dx, u.dy = 0, 0
		u.line(b.inset(-3, -3), n+3, 2.5, u.theme.accent.fade(0.9))
		u.dx, u.dy = dx, dy
	}
	u.regions = append(u.regions, r)
}

// Drawing. Coordinates are points, edges land on whole pixels.

func (u *ui) snap(v float32) float32 { return float32(math.Round(float64(v * u.scale))) }
func (u *ui) push(o op, grow float32) {
	c := area{int(u.snap(u.clip.x)), int(u.snap(u.clip.y)), int(u.snap(u.clip.x + u.clip.w)), int(u.snap(u.clip.y + u.clip.h))}
	if o.mask != nil {
		x, y := int(o.x)+o.mask.x, int(o.y)+o.mask.y
		o.box = area{x, y, x + o.mask.w, y + o.mask.h}
	} else {
		o.box = area{int(math.Floor(float64(o.x - grow))), int(math.Floor(float64(o.y - grow))), int(math.Ceil(float64(o.x + o.w + grow))), int(math.Ceil(float64(o.y + o.h + grow)))}
	}
	if o.box = o.box.cut(c); !o.box.empty() {
		u.ops = append(u.ops, o)
	}
}
func (u *ui) place(k shape, b box, r float32) op {
	x, y := u.snap(b.x+u.dx), u.snap(b.y+u.dy)
	return op{kind: k, x: x, y: y, w: u.snap(b.x+u.dx+b.w) - x, h: u.snap(b.y+u.dy+b.h) - y, r: r * u.scale}
}
func (u *ui) fill(b box, r float32, c ink) { u.shade(b, r, c, c) }
func (u *ui) shade(b box, r float32, from, to ink) {
	o := u.place(fillShape, b, r)
	o.from, o.to = from.fade(u.alpha), to.fade(u.alpha)
	if (o.from|o.to)&255 != 0 {
		u.push(o, 0)
	}
}
func (u *ui) line(b box, r, width float32, c ink) { u.rim(b, r, width, c, c) }
func (u *ui) rim(b box, r, width float32, from, to ink) {
	o := u.place(lineShape, b, r)
	o.s, o.from, o.to = max(width*u.scale, 1), from.fade(u.alpha), to.fade(u.alpha)
	if (o.from|o.to)&255 != 0 {
		u.push(o, 0)
	}
}
func (u *ui) shadow(b box, r, size, down float32, c ink) {
	b.y += down
	o := u.place(shadowShape, b, r)
	o.s, o.from, o.a0 = size*u.scale, c.fade(u.alpha), down*u.scale
	if o.from&255 != 0 {
		u.push(o, o.s)
	}
}
func (u *ui) ring(b box, width, from, to float32, c, d ink) {
	o := u.place(ringShape, b, 0)
	o.s, o.from, o.to = width*u.scale, c.fade(u.alpha), d.fade(u.alpha)
	o.a0, o.a1 = float32(math.Round(float64(from*720)))/720, float32(math.Round(float64(to*720)))/720
	u.push(o, 0)
}
func (u *ui) image(p *picture, b box, r float32, gen int, sharp bool) {
	o := u.place(imageShape, b, r)
	if sharp && (int(o.w) != p.w || int(o.h) != p.h) {
		key := scaleKey{p, int(o.w), int(o.h)}
		small := u.scales[key]
		if small == nil {
			small = p.scaled(key.w, key.h)
			u.scales[key] = small
		}
		p = small
	}
	o.pic, o.gen, o.from = p, gen, ink(0xffffffff).fade(u.alpha)
	u.push(o, 0)
}

// frost is the glass material: blurred light from behind, a tint and a bright rim.
func (u *ui) frost(b box, r, blur float32, tint ink) {
	o := u.place(frostShape, b, r)
	o.s, o.from, o.to = blur*u.scale, tint, tint
	if u.alpha > 0.02 {
		if u.alpha < 1 { // While fading in, a plain tint is indistinguishable and cheaper.
			o.kind = fillShape
			o.from = o.from.fade(u.alpha)
			o.to = o.from
		}
		u.push(o, 0)
	}
	u.rim(b, r, 1, u.theme.rimTop, u.theme.rimLow)
}
func (u *ui) glyphs(l *textLine, st style, x, base float32) {
	c := st.color.fade(u.alpha)
	if c&255 == 0 {
		return
	}
	left := (x + u.dx) * u.scale
	y := u.snap(base + u.dy)
	for _, g := range l.letters {
		at := left + g.x
		whole := float32(math.Floor(float64(at)))
		part := uint8((at - whole) * 4)
		if m := u.type_.mask(g, st.size, part&3); m != nil {
			u.push(op{kind: maskShape, x: whole, y: y, from: c, mask: m}, 0)
		}
	}
}

const (
	startSide = iota
	middle
	endSide
)

// text draws one line inside b, shortened to fit and centered vertically.
func (u *ui) text(s string, b box, st style, side int) float32 {
	if s == "" {
		return 0
	}
	s = u.type_.fit(s, st, b.w)
	l := u.type_.lay(s, st)
	w := l.width / u.type_.scale
	x := b.x
	switch side {
	case middle:
		x += (b.w - w) / 2
	case endSide:
		x += b.w - w
	}
	u.glyphs(l, st, x, b.y+b.h/2+st.size*0.364) // Half of Inter's capital height.
	return w
}

// paragraph wraps text and returns the height it used.
func (u *ui) paragraph(s string, x, y, w float32, st style, side int) float32 {
	step := float32(math.Round(float64(st.size * 1.42)))
	for _, line := range u.type_.wrap(s, st, w) {
		u.text(line, box{x, y, w + 2, step}, st, side)
		y += step
	}
	return step * float32(len(u.type_.wrap(s, st, w)))
}
func (u *ui) icon(name string, b box, size float32, c ink) {
	m := u.type_.icon(name, size)
	x, y := u.snap(b.x+u.dx+(b.w-size)/2), u.snap(b.y+u.dy+(b.h-size)/2)
	u.push(op{kind: maskShape, x: x, y: y, from: c.fade(u.alpha), mask: m}, 0)
}

// within limits drawing and clicks to b while f runs.
func (u *ui) within(b box, f func()) {
	old := u.clip
	b.x += u.dx
	b.y += u.dy
	u.clip = old.cut(b)
	f()
	u.clip = old
}

// moved draws f shifted and faded.
func (u *ui) moved(dx, dy, alpha float32, f func()) {
	ox, oy, oa := u.dx, u.dy, u.alpha
	u.dx, u.dy, u.alpha = ox+dx, oy+dy, oa*alpha
	f()
	u.dx, u.dy, u.alpha = ox, oy, oa
}

type theme struct {
	dark                             bool
	back, backTop                    ink
	sidebar, sideTint                ink
	card, cardTop, hair              ink
	text, second, third              ink
	accent, onAccent, accentText     ink
	hover, press                     ink
	control, controlHot, knob, track ink
	menu, sheet, shade, bar          ink
	rimTop, rimLow, shadow           ink
	red, yellow, green, well         ink
}

var darkTheme = theme{
	dark: true, back: 0x151619ff, backTop: 0x1b1d21ff, sidebar: 0x202227ff, sideTint: 0x26292fff,
	card: 0xffffff0e, cardTop: 0xffffff13, hair: 0xffffff14,
	text: 0xf5f5f7ff, second: 0xa6a7aeff, third: 0x9b9ca4ff,
	accent: 0x63e2b7ff, onAccent: 0x04261bff, accentText: 0x63e2b7ff,
	hover: 0xffffff12, press: 0xffffff1f,
	control: 0xffffff18, controlHot: 0xffffff26, knob: 0xffffffff, track: 0xffffff24,
	menu: 0x2b2d33c4, sheet: 0x26282eff, shade: 0x00000080, bar: 0x17181bc0,
	rimTop: 0xffffff38, rimLow: 0xffffff10, shadow: 0x00000066,
	red: 0xff6b63ff, yellow: 0xffd60aff, green: 0x32d74bff, well: 0x0000003c,
}
var lightTheme = theme{
	back: 0xf2f2f6ff, backTop: 0xf7f7faff, sidebar: 0xfdfdfeff, sideTint: 0xf8f8fbff,
	card: 0xffffffff, cardTop: 0xffffffff, hair: 0x0000001a,
	text: 0x1d1d1fff, second: 0x65656bff, third: 0x6f6f76ff,
	accent: 0x07805aff, onAccent: 0xffffffff, accentText: 0x087a57ff,
	hover: 0x0000000c, press: 0x00000018,
	control: 0x00000012, controlHot: 0x0000001e, knob: 0xffffffff, track: 0x00000020,
	menu: 0xfafafcd0, sheet: 0xfbfbfdff, shade: 0x00000050, bar: 0xf6f6f9c8,
	rimTop: 0xffffffd0, rimLow: 0x0000001c, shadow: 0x00000030,
	red: 0xd42a22ff, yellow: 0xe0a800ff, green: 0x249a3dff, well: 0x0000000a,
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
