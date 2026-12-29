package main

import (
	"math"
	"strings"
	"time"
	"unicode"
)

// Controls shared by every page. All of them work with the mouse and keyboard.

const (
	bodySize, noteSize = 14, 12.5
	rowTall, noteTall  = 46, 62
)

func (a *app) st(w weight, size float32, c ink) style { return style{weight: w, size: size, color: c} }

const (
	plainButton = iota
	mainButton
	dangerButton
	bareButton
	filmButton // On top of a picture.
)

type buttonLook struct {
	kind  int
	icon  string
	hint  string // A shortcut, shown after the label.
	off   bool
	name  string // For screen readers when there is no label.
	small bool
	tint  ink
	after bool // The icon follows the label.
}

func (a *app) button(id, label string, b box, look buttonLook, click func()) {
	u, t := a.ui, a.ui.theme
	hot := u.spring(id+"/hot", on(u.hot == id && !look.off), 0.18)
	held := u.spring(id+"/held", on(u.hot == id && u.held == id && !look.off), 0.12)
	back, text := mixInk(t.control, t.controlHot, hot), t.text
	r := b.h / 2
	switch look.kind {
	case mainButton:
		back = mixInk(t.accent, 0xffffffff, hot*0.14)
		text = t.onAccent
	case dangerButton:
		back = mixInk(t.red, 0xffffffff, hot*0.12)
		text = 0xffffffff
		if t.dark {
			text = 0x2a0402ff
		}
	case bareButton:
		back = t.hover.fade(hot)
	case filmButton:
		back, text = mixInk(0xffffff00, 0xffffff2e, hot), 0xffffffff
	}
	if look.tint != 0 {
		text = look.tint
	}
	back = mixInk(back, back&255|0x00000000, held*0.22)
	u.moved(0, held*0.75, 1, func() {
		fade := float32(1)
		if look.off {
			fade = 0.42
		}
		u.moved(0, 0, fade, func() {
			u.fill(b, r, back)
			if look.kind == plainButton {
				u.rim(b, r, 1, t.rimTop.fade(0.8), t.rimLow.fade(0.5))
			} else if look.kind == mainButton {
				u.rim(b, r, 1, 0xffffff70, 0xffffff10)
			}
			size := float32(bodySize)
			if look.small {
				size = 13
			}
			st := a.st(semibold, size, text)
			hint := a.st(medium, size-1.5, text.fade(0.62))
			w := u.type_.width(label, st)
			total := w
			if look.icon != "" {
				total += 18
				if label != "" {
					total += 7
				}
			}
			if look.hint != "" {
				total += 10 + u.type_.width(look.hint, hint)
			}
			x := b.x + max((b.w-total)/2, 8)
			if look.after {
				u.icon(look.icon, box{x + w + 6, b.y, 18, b.h}, 12, text)
			} else if look.icon != "" {
				u.icon(look.icon, box{x, b.y, 18, b.h}, 17, text)
				x += 18 + 7
			}
			if label != "" {
				u.text(label, box{x, b.y, min(w, b.x+b.w-x-6) + 1, b.h}, st, startSide)
				x += w + 10
			}
			if look.hint != "" {
				u.text(look.hint, box{x, b.y, b.x + b.w - x, b.h}, hint, startSide)
			}
		})
	})
	r2 := region{id: id, at: b, focus: !look.off, name: label + look.name + ", button", round: r}
	if !look.off {
		r2.click = click
	}
	u.add(r2)
}

func (a *app) toggle(id, name string, x, y float32, value, off bool, change func()) {
	u, t := a.ui, a.ui.theme
	b := box{x, y, 44, 26}
	k := u.spring(id+"/on", on(value), 0.28)
	held := u.spring(id+"/held", on(u.held == id), 0.18)
	fade := float32(1)
	if off {
		fade = 0.4
	}
	u.moved(0, 0, fade, func() {
		u.fill(b, 13, mixInk(t.track, t.accent, k))
		wide := 22 + 4*held
		knob := box{b.x + 2 + (b.w-4-wide)*k, b.y + 2, wide, 22}
		u.shadow(knob, 11, 5, 1.5, 0x00000048)
		u.fill(knob, 11, t.knob)
	})
	state := "off"
	if value {
		state = "on"
	}
	r := region{id: id, at: b, focus: !off, name: name + ", switch, " + state, round: 13}
	if !off {
		r.click = change
	}
	u.add(r)
}

// slide is a thin track with a knob, for volume and position.
func (a *app) slide(id, name string, b box, value float32, light bool, step float32, set func(v float32, done bool)) {
	u, t := a.ui, a.ui.theme
	hot := u.spring(id+"/hot", on(u.hot == id || u.held == id), 0.2)
	base, full := t.track, t.accent
	if light {
		base, full = 0xffffff40, 0xffffffff
	}
	tall := 5 + 2*hot
	line := box{b.x, b.y + (b.h-tall)/2, b.w, tall}
	u.fill(line, tall/2, base)
	at := min(max(value, 0), 1) * b.w
	if at > 1 {
		u.within(box{b.x, b.y, at, b.h}, func() { u.fill(line, tall/2, full) })
	}
	n := 13 + 4*hot
	knob := box{b.x + min(max(at, n/2), b.w-n/2) - n/2, b.y + (b.h-n)/2, n, n}
	u.shadow(knob, n/2, 4, 1, 0x00000050)
	u.fill(knob, n/2, t.knob)
	part := func(x float32) float32 { return min(max((x-b.x-u.dx)/b.w, 0), 1) }
	u.add(region{id: id, at: b, focus: true, name: name + ", slider", round: 8,
		press:   func(x, _ float32) { set(part(x), false) },
		drag:    func(x, _ float32) { set(part(x), false) },
		release: func() { set(part(u.x), true) },
		key: func(k int, _, _ bool) bool {
			switch k {
			case keyLeft, keyDown:
				set(min(max(value-step, 0), 1), true)
			case keyRight, keyUp:
				set(min(max(value+step, 0), 1), true)
			default:
				return false
			}
			return true
		}})
}

func (a *app) segments(id string, b box, names []string, chosen int, pick func(int)) {
	u, t := a.ui, a.ui.theme
	u.fill(b, 11, t.control)
	w := (b.w - 6) / float32(len(names))
	if chosen >= 0 {
		x := b.x + 3 + w*u.spring(id+"/at", float32(chosen), 0.3)
		lift := box{x, b.y + 3, w, b.h - 6}
		u.shadow(lift, 8, 6, 1, t.shadow.fade(0.5))
		face := ink(0x5d6068ff)
		if !t.dark {
			face = 0xffffffff
		}
		u.fill(lift, 8, face)
		u.rim(lift, 8, 1, t.rimTop, t.rimLow)
	}
	for i, name := range names {
		at := box{b.x + 3 + w*float32(i), b.y + 3, w, b.h - 6}
		w := medium
		if i == chosen {
			w = semibold
		}
		u.text(name, at.inset(6, 0), a.st(w, 13, t.text), middle)
		state := ""
		if i == chosen {
			state = ", selected"
		}
		u.add(region{id: id + name, at: at, focus: true, name: name + ", tab" + state, click: func() { pick(i) }})
	}
}

// Menus.

type menuItem struct {
	title, icon, hint string
	checked, danger   bool
	off, gap          bool // gap draws a separator above.
	act               func()
}
type menu struct {
	at      box
	items   []menuItem
	right   bool // Line up with the anchor's right edge.
	picked  int
	open    bool
	scroll  float32
	restore string
}

func (a *app) popup(id string, at box, items []menuItem, right bool) {
	m := &menu{at: at, items: items, right: right, picked: -1, open: true, restore: a.ui.aim}
	if a.ui.keys {
		m.picked = 0
		for i, it := range items {
			if it.checked {
				m.picked = i
			}
		}
	}
	delete(a.ui.springs, "menu")
	a.menu = m
}
func (a *app) closeMenu() {
	if a.menu != nil {
		a.menu.open = false
		a.ui.focusFirst = a.menu.restore
	}
}
func (m *menu) step(by int) {
	for i := 0; i < len(m.items); i++ {
		m.picked = (m.picked + by + len(m.items)) % len(m.items)
		if !m.items[m.picked].off {
			return
		}
	}
}
func (a *app) menuKey(k int) {
	m := a.menu
	switch k {
	case keyDown, keyTab:
		m.step(1)
	case keyUp:
		m.step(-1)
	case keyEnter, keySpace:
		if m.picked >= 0 && !m.items[m.picked].off {
			a.closeMenu()
			m.items[m.picked].act()
		}
	case keyEscape, keyLeft:
		a.closeMenu()
	}
	if m.picked >= 0 {
		a.ui.announced = m.items[m.picked].title + ", menu item"
	}
}
func (a *app) drawMenu() {
	m := a.menu
	if m == nil {
		return
	}
	u, t := a.ui, a.ui.theme
	k := u.enter("menu", 0, on(m.open), 0.2)
	if !m.open && k < 0.02 {
		a.menu = nil
		return
	}
	const tall, pad = 30, 6
	st, hint := a.st(medium, 13.5, t.text), a.st(regular, 12.5, t.third)
	wide, total := m.at.w, float32(2*pad)
	marks := false
	for _, it := range m.items {
		w := u.type_.width(it.title, st) + 60
		if it.hint != "" {
			w += u.type_.width(it.hint, hint) + 24
		}
		wide = max(wide, w)
		total += tall
		if it.gap {
			total += 9
		}
		marks = marks || it.checked
	}
	wide = min(wide, 360)
	view := min(total, u.h-24)
	x, y := m.at.x, m.at.y+m.at.h+6
	if m.right {
		x = m.at.x + m.at.w - wide
	}
	if y+view > u.h-10 {
		y = m.at.y - 6 - view
	}
	y = min(max(y, 10), u.h-10-view)
	x = min(max(x, 10), u.w-10-wide)
	b := box{x, y, wide, view}
	if m.open {
		u.regions = u.regions[:0]
		u.add(region{id: "menu/out", at: box{0, 0, u.w, u.h}, press: func(_, _ float32) { a.closeMenu() }, right: a.closeMenu})
		u.add(region{id: "menu/in", at: b, scroll: func(by float32, _ bool) { m.scroll = min(max(m.scroll+by, 0), total-view) }})
	}
	u.moved(0, (k-1)*8, k, func() {
		u.shadow(b, 14, 26, 8, t.shadow)
		u.frost(b, 14, 22, t.menu)
		u.within(b.inset(0, 1), func() {
			y := b.y + pad - m.scroll
			for i, it := range m.items {
				if it.gap {
					u.fill(box{b.x + 14, y + 4, b.w - 28, 1}, 0, t.hair)
					y += 9
				}
				id := "menu/" + it.title
				row := box{b.x + pad, y, b.w - 2*pad, tall}
				y += tall
				if u.hot == id && u.springs["menu"].goal == 1 && !u.keys {
					m.picked = i
				}
				color, mark := t.text, t.second
				if it.danger {
					color, mark = t.red, t.red
				}
				if it.off {
					color = t.third
				} else if m.picked == i {
					u.fill(row, 9, t.accent)
					color, mark = t.onAccent, t.onAccent
				}
				left := row.x + 10
				if marks {
					if it.checked {
						u.icon("check", box{left - 2, row.y, 16, tall}, 13, mark|255)
					}
					left += 20
				} else if it.icon != "" {
					u.icon(it.icon, box{left, row.y, 16, tall}, 15, mark)
					left += 25
				}
				u.text(it.title, box{left, row.y, row.x + row.w - left - 8, tall}, a.st(medium, 13.5, color), startSide)
				if it.hint != "" {
					h := hint
					if m.picked == i {
						h.color = t.onAccent.fade(0.7)
					}
					u.text(it.hint, box{left, row.y, row.x + row.w - left - 10, tall}, h, endSide)
				}
				if m.open && !it.off {
					u.add(region{id: id, at: row, name: it.title, click: func() { a.closeMenu(); it.act() }})
				}
			}
		})
	})
}

// choice is the closed face of a pop-up menu.
func (a *app) choice(id, name, value string, right, cy float32, off bool, items func() []menuItem) {
	u, t := a.ui, a.ui.theme
	st := a.st(medium, 13.5, t.second)
	w := min(u.type_.width(value, st)+38, 240)
	b := box{right - w, cy - 15, w, 30}
	hot := u.spring(id+"/hot", on(u.hot == id && !off), 0.18)
	fade := float32(1)
	if off {
		fade = 0.45
	}
	u.moved(0, 0, fade, func() {
		u.fill(b, 9, t.hover.fade(hot))
		u.text(value, box{b.x + 10, b.y, b.w - 34, b.h}, st, startSide)
		u.icon("updown", box{b.x + b.w - 25, b.y, 16, b.h}, 13, t.third)
	})
	r := region{id: id, at: b, focus: !off, name: name + ", " + value + ", pop-up button", round: 9}
	if !off {
		r.click = func() { a.popup(id, box{b.x + u.dx, b.y + u.dy, b.w, b.h}, items(), true) }
	}
	u.add(r)
}

// Sheets.

type sheet struct {
	title, text, ok, cancel string
	danger, open            bool
	yes                     func()
	wide, tall              float32
	body                    func(b box)
	restore                 string
	live                    func(s *sheet) // Updates the sheet before each frame.
	stay                    bool           // The main button does not close it.
	gone                    func()         // Runs when it is closed without the main button.
}

func (a *app) present(s *sheet) {
	s.open, s.restore = true, a.ui.aim
	if s.wide == 0 {
		s.wide = 380
	}
	delete(a.ui.springs, "sheet")
	a.sheet = s
	a.ui.focusFirst = "sheet/ok"
	if s.danger {
		a.ui.focusFirst = "sheet/cancel"
	}
}
func (a *app) closeSheet() {
	if s := a.sheet; s != nil {
		if s.open && s.gone != nil {
			s.gone()
		}
		s.open = false
		a.ui.focusFirst = s.restore
	}
}
func (a *app) confirm(title, text, ok string, danger bool, yes func()) {
	a.present(&sheet{title: title, text: text, ok: ok, cancel: "Cancel", danger: danger, yes: yes})
}

// alert splits a recorder message into a headline and its explanation.
func (a *app) alert(message string) {
	head, rest, _ := strings.Cut(message, ". ")
	a.present(&sheet{title: strings.TrimSuffix(head, "."), text: rest, ok: "OK"})
}
func (a *app) accept() {
	s := a.sheet
	if !s.stay {
		s.gone = nil
		a.closeSheet()
	}
	if s.yes != nil {
		s.yes()
	}
}
func (a *app) drawSheet() {
	s := a.sheet
	if s == nil {
		return
	}
	u, t := a.ui, a.ui.theme
	if s.live != nil && s.open {
		s.live(s)
	}
	k := u.enter("sheet", 0, on(s.open), 0.26)
	if !s.open && k < 0.02 {
		a.sheet = nil
		return
	}
	if s.open {
		u.regions = u.regions[:0]
		u.add(region{id: "sheet/out", at: box{0, 0, u.w, u.h}})
	}
	u.moved(0, 0, k, func() { u.fill(box{0, 0, u.w, u.h}, 0, t.shade) })
	const pad = 24
	head, body := a.st(semibold, 17, t.text), a.st(regular, 13.5, t.second)
	inner := s.wide - 2*pad
	tall := float32(pad)
	titles := u.type_.wrap(s.title, head, inner)
	tall += 24 * float32(len(titles))
	if s.text != "" {
		tall += 6 + 19*float32(len(u.type_.wrap(s.text, body, inner)))
	}
	if s.body != nil {
		tall += 16 + s.tall
	}
	tall += 22 + 36 + pad - 4
	b := box{float32(math.Round(float64(u.w-s.wide) / 2)), float32(math.Round(float64(u.h-tall) / 2.2)), s.wide, tall}
	u.moved(0, (1-k)*18, k, func() {
		u.shadow(b, 24, 46, 14, t.shadow)
		u.fill(b, 24, t.sheet)
		u.rim(b, 24, 1, t.rimTop, t.rimLow)
		y := b.y + pad
		for _, line := range titles {
			u.text(line, box{b.x + pad, y, inner, 24}, head, startSide)
			y += 24
		}
		if s.text != "" {
			y += 6
			for _, line := range u.type_.wrap(s.text, body, inner) {
				u.text(line, box{b.x + pad, y, inner + 2, 19}, body, startSide)
				y += 19
			}
		}
		if s.body != nil {
			y += 16
			s.body(box{b.x + pad, y, inner, s.tall})
			y += s.tall
		}
		y += 22
		x := b.x + b.w - pad
		if s.ok != "" {
			w := max(u.type_.width(s.ok, a.st(semibold, bodySize, 0))+40, 96)
			kind := mainButton
			if s.danger {
				kind = dangerButton
			}
			a.button("sheet/ok", s.ok, box{x - w, y, w, 36}, buttonLook{kind: kind}, a.accept)
			x -= w + 10
		}
		if s.cancel != "" {
			w := max(u.type_.width(s.cancel, a.st(semibold, bodySize, 0))+40, 96)
			a.button("sheet/cancel", s.cancel, box{x - w, y, w, 36}, buttonLook{}, a.closeSheet)
		}
	})
	if !s.open {
		return
	}
	if u.announced == "" && k == 0 {
		u.announced = s.title + ". " + s.text
	}
}

// Toasts report something that finished, without asking for a click.

type toast struct {
	icon, text string
	until      time.Time
	bad        bool
}

func (a *app) tell(icon, text string, bad bool) {
	stay := 2600 * time.Millisecond
	if bad {
		stay = 6 * time.Second
	}
	a.toast = &toast{icon, text, time.Now().Add(stay), bad}
	a.ui.announced = text
	delete(a.ui.springs, "toast")
	a.host.after(stay+20*time.Millisecond, func() {})
}
func (a *app) drawToast() {
	n := a.toast
	if n == nil {
		return
	}
	u, t := a.ui, a.ui.theme
	k := u.enter("toast", 0, on(time.Now().Before(n.until)), 0.32)
	if k < 0.02 && time.Now().After(n.until) {
		a.toast = nil
		return
	}
	st := a.st(semibold, 13.5, t.text)
	line := u.type_.fit(n.text, st, u.w-160)
	w := u.type_.width(line, st) + 62
	b := box{(u.w - w) / 2, u.h - 66, w, 42}
	if a.player.name != "" && !a.player.large {
		b.y = u.h - 172 // Clear of the player's controls.
	}
	color := t.accentText
	if n.bad {
		color = t.red
	}
	u.moved(0, (1-k)*24, k, func() {
		u.shadow(b, 21, 22, 6, t.shadow)
		u.frost(b, 21, 20, t.menu)
		u.icon(n.icon, box{b.x + 15, b.y, 20, b.h}, 18, color)
		u.text(line, box{b.x + 43, b.y, w, b.h}, st, startSide)
	})
}

// field is the one text field that can be active at a time.
type field struct {
	text     []rune
	at, from int // Caret and the other end of the selection.
	limit    int
	enter    func()
}

func (f *field) span() (int, int) { return min(f.at, f.from), max(f.at, f.from) }
func (f *field) put(s string) {
	x, y := f.span()
	var add []rune
	for _, r := range s {
		if !unicode.IsControl(r) {
			add = append(add, r)
		}
	}
	if room := f.limit - (len(f.text) - (y - x)); len(add) > room {
		add = add[:max(room, 0)]
	}
	f.text = append(append(append([]rune{}, f.text[:x]...), add...), f.text[y:]...)
	f.at = x + len(add)
	f.from = f.at
}
func (a *app) fieldKey(f *field, k int, ctrl, shift bool) bool {
	x, y := f.span()
	go_ := func(n int) {
		f.at = min(max(n, 0), len(f.text))
		if !shift {
			f.from = f.at
		}
	}
	switch {
	case ctrl && k == 'A':
		f.from, f.at = 0, len(f.text)
	case ctrl && (k == 'C' || k == 'X'):
		if y > x {
			a.host.copyText(string(f.text[x:y]))
			if k == 'X' {
				f.put("")
			}
		}
	case ctrl && k == 'V':
		f.put(a.host.pasteText())
	case k == keyLeft && !shift && x != y:
		go_(x)
	case k == keyRight && !shift && x != y:
		go_(y)
	case k == keyLeft:
		go_(f.at - 1)
	case k == keyRight:
		go_(f.at + 1)
	case k == keyHome || k == keyUp:
		go_(0)
	case k == keyEnd || k == keyDown:
		go_(len(f.text))
	case k == keyBack || k == keyDelete:
		if x == y {
			if k == keyBack && x > 0 {
				f.from = x - 1
			} else if k == keyDelete && y < len(f.text) {
				f.from = y + 1
			}
		}
		f.put("")
	case k == keyEnter && f.enter != nil:
		f.enter()
	case k == keySpace: // Arrives as text.
	default:
		return false
	}
	return true
}
func (a *app) textField(id, name, empty string, b box, f *field) {
	u, t := a.ui, a.ui.theme
	st := a.st(regular, bodySize, t.text)
	u.fill(b, 10, t.well)
	active := u.aim == id
	edge := t.hair
	if active {
		edge = t.accent
	}
	u.line(b, 10, 1.5, edge)
	left := b.x + 12
	where := func(n int) float32 { return u.type_.width(string(f.text[:n]), st) }
	shift := float32(0)
	if active {
		shift = max(where(f.at)-(b.w-28), 0)
	}
	nearest := func(x float32) int {
		best, n := float32(1e9), 0
		for i := 0; i <= len(f.text); i++ {
			if d := left - shift + where(i) + u.dx - x; max(d, -d) < best {
				best, n = max(d, -d), i
			}
		}
		return n
	}
	u.within(b.inset(8, 2), func() {
		if len(f.text) == 0 {
			u.text(empty, box{left, b.y, b.w - 24, b.h}, a.st(regular, bodySize, t.third), startSide)
		}
		if x, y := f.span(); active && x != y {
			u.fill(box{left - shift + where(x), b.y + 8, where(y) - where(x), b.h - 16}, 3, t.accent.fade(0.35))
		}
		u.glyphs(u.type_.lay(string(f.text), st), st, left-shift, b.y+b.h/2+st.size*0.364)
		if active {
			u.fill(box{left - shift + where(f.at) - 0.5, b.y + 9, 1.5, b.h - 18}, 0, t.accent)
		}
	})
	u.add(region{id: id, at: b, focus: true, cursor: textCursor, name: name + ", text field, " + string(f.text), round: 10,
		press: func(x, _ float32) { f.at = nearest(x); f.from = f.at },
		drag:  func(x, _ float32) { f.at = nearest(x) },
		typed: func(r rune) { f.put(string(r)) },
		key:   func(k int, ctrl, shift bool) bool { return a.fieldKey(f, k, ctrl, shift) }})
}

// Grouped rows, as in a settings app.

type row struct {
	id, icon    string
	tint        ink
	pic         *picture
	title, note string
	value       string
	menu        func() []menuItem // A pop-up button.
	flip        func()            // A switch.
	on, off     bool
	click       func() // The whole row opens something.
	button      string // A button at the end.
	main        bool
	mono        bool
}

func (r row) tall() float32 {
	if r.note != "" {
		return noteTall
	}
	return rowTall
}
func groupTall(rows []row) float32 {
	h := float32(0)
	for _, r := range rows {
		h += r.tall()
	}
	return h
}
func (a *app) heading(s string, x, y, w float32) float32 {
	a.ui.text(s, box{x + 4, y, w - 8, 20}, a.st(semibold, 13, a.ui.theme.second), startSide)
	return 28
}
func (a *app) footnote(s string, x, y, w float32) float32 {
	return 8 + a.ui.paragraph(s, x+4, y+8, w-8, a.st(regular, noteSize, a.ui.theme.second), startSide)
}
func (a *app) card(b box) {
	u, t := a.ui, a.ui.theme
	u.shade(b, 16, t.cardTop, t.card)
	u.rim(b, 16, 1, t.rimTop.fade(0.5), t.rimLow.fade(0.7))
	if !t.dark {
		u.line(b, 16, 1, 0x00000010)
	}
}

// group draws a card of rows and returns its height.
func (a *app) group(x, y, w float32, rows []row) float32 {
	u, t := a.ui, a.ui.theme
	b := box{x, y, w, groupTall(rows)}
	a.card(b)
	for i, r := range rows {
		line := box{x, y, w, r.tall()}
		y += line.h
		left := x + 16
		if r.click != nil {
			hot := u.spring(r.id+"/row", on(u.hot == r.id), 0.2)
			u.fill(line.inset(4, 4), 12, t.hover.fade(hot))
		}
		fade := float32(1)
		if r.off {
			fade = 0.45
		}
		u.moved(0, 0, fade, func() {
			if r.pic != nil {
				u.image(r.pic, box{left, line.y + (line.h-30)/2, 30, 30}, 7, 0, true)
				left += 42
			} else if r.icon != "" {
				tile := box{left, line.y + (line.h-28)/2, 28, 28}
				u.shade(tile, 7.5, mixInk(r.tint, 0xffffffff, 0.16), r.tint)
				u.icon(r.icon, tile, 17, 0xffffffff)
				left += 40
			}
			if i > 0 {
				u.fill(box{left, line.y, x + w - left - 16, 1}, 0, t.hair)
			}
			room := x + w - 16 - left
			if r.menu != nil || r.flip != nil || r.button != "" || r.value != "" {
				room -= min(max(u.type_.width(r.value, a.st(medium, 13.5, 0))+50, 60), room*0.62)
			}
			if r.note == "" {
				u.text(r.title, box{left, line.y, room, line.h}, a.st(medium, bodySize, t.text), startSide)
			} else {
				u.text(r.title, box{left, line.y + 11, room, 20}, a.st(medium, bodySize, t.text), startSide)
				u.text(r.note, box{left, line.y + 31, room, 18}, a.st(regular, noteSize, t.second), startSide)
			}
		})
		right, cy := x+w-16, line.y+line.h/2
		switch {
		case r.menu != nil:
			a.choice(r.id, r.title, r.value, right+8, cy, r.off, r.menu)
		case r.flip != nil:
			a.toggle(r.id, r.title, right-44, cy-13, r.on, r.off, r.flip)
		case r.button != "":
			bw := u.type_.width(r.button, a.st(semibold, 13, 0)) + 30
			look := buttonLook{small: true, off: r.off}
			if r.main {
				look.kind = mainButton
			}
			a.button(r.id+"/button", r.button, box{right - bw, cy - 15, bw, 30}, look, r.click)
		default:
			if r.click != nil {
				u.icon("right", box{right - 14, line.y, 14, line.h}, 13, t.third)
				right -= 22
			}
			st := a.st(regular, 13.5, t.second)
			st.even = r.mono
			u.text(r.value, box{left, line.y, right - left, line.h}, st, endSide)
			if r.click != nil {
				u.add(region{id: r.id, at: line, focus: true, name: r.title + ", " + r.value + ", button", click: r.click, round: 12})
			}
		}
	}
	return b.h
}

// Scrolling.

type scroller struct {
	at, goal float32
	tall     float32 // Content height, from the last frame.
	view     box
	held     float32
}

func (a *app) scroll(id string) *scroller {
	s := a.scrolls[id]
	if s == nil {
		s = &scroller{}
		a.scrolls[id] = s
	}
	return s
}

// scrolled draws a page that can be taller than its view. f returns its height.
func (a *app) scrolled(id string, view box, f func(top float32) float32) {
	u, t := a.ui, a.ui.theme
	s := a.scroll(id)
	limit := max(s.tall-view.h, 0)
	s.goal = min(max(s.goal, 0), limit)
	s.view = view
	s.at = u.spring("scroll/"+id, s.goal, 0.24)
	at := u.snap(s.at) / u.scale
	jump := func(v float32) {
		s.goal = min(max(v, 0), limit)
		if p := u.springs["scroll/"+id]; p != nil {
			p.at, p.speed, p.goal = s.goal, 0, s.goal
		}
	}
	u.add(region{id: "scroll/" + id, at: view, scroll: func(by float32, smooth bool) {
		if smooth {
			jump(s.goal + by)
		} else {
			s.goal = min(max(s.goal+by, 0), limit)
		}
	}})
	from := len(u.regions)
	u.within(view, func() { s.tall = f(view.y - at) })
	for i := from; i < len(u.regions); i++ {
		if r := &u.regions[i]; r.reveal == nil {
			whole := r.whole
			r.reveal = func() {
				if whole.y < view.y+70 {
					s.goal -= view.y + 70 - whole.y
				} else if end := whole.y + whole.h; end > view.y+view.h-20 {
					s.goal += end - (view.y + view.h - 20)
				}
			}
		}
	}
	if limit <= 0 {
		return
	}
	bar := "bar/" + id
	area := view.h - 76
	size := max(area*view.h/s.tall, 36)
	y := view.y + 64 + (area-size)*min(s.at/limit, 1)
	show := u.spring(bar+"/show", on(u.hot == bar || u.held == bar || u.inside && view.has(u.x, u.y)), 0.35)
	fat := u.spring(bar+"/fat", on(u.hot == bar || u.held == bar), 0.2)
	w := 5 + 3*fat
	u.fill(box{view.x + view.w - 4 - w, y, w, size}, w/2, t.text.fade(0.30*show))
	u.add(region{id: bar, at: box{view.x + view.w - 14, view.y + 60, 14, view.h - 68},
		press: func(_, py float32) { s.held = py; s.tall = max(s.tall, 1); a.barFrom = s.goal },
		drag:  func(_, py float32) { jump(a.barFrom + (py-s.held)*limit/max(area-size, 1)) }})
}
