package main

import (
	"fmt"
	"strings"
	"time"
)

func (a *app) homePage(view box) {
	if len(a.state.Games) == 0 {
		a.welcome(view)
		return
	}
	a.page_("Home", "Home", view, nil, func(x, y, w float32) float32 {
		top := y
		y += a.hero(x, y, w) + 24
		gap := float32(20)
		half := (w - gap) / 2
		tall := a.now(x+half+gap, y, half)
		tall = max(tall, a.newest(x, y, half, tall))
		y += tall
		if a.details {
			s := a.state
			c := s.Effective
			y += 24
			y += a.heading("Recorder", x, y, w)
			y += a.group(x, y, w, []row{
				{icon: "cpu", tint: 0x4f7df0ff, title: "Processor", value: a.cpu, mono: true},
				{icon: "memory", tint: 0x8a63e8ff, title: "Memory", value: a.mem, mono: true},
				{icon: "frames", tint: 0x2aa58aff, title: "Replay buffer", value: fmt.Sprintf("%.0f MB", float64(s.Bytes)/1e6), mono: true},
				{icon: "film", tint: 0xe0793bff, title: "Video", value: fmt.Sprintf("%s, %d Mbps, %s", nativeOption(7, c.Codec), c.Mbps, s.Encoder)},
			})
		}
		return y - top
	})
}

func (a *app) hero(x, y, w float32) float32 {
	u, t, s := a.ui, a.ui.theme, a.state
	const tall = 224
	b := box{x, y, w, tall}
	a.card(b)
	word, c := a.mood()
	full := max(s.Effective.Seconds, 1)
	part := u.spring("ring", min(float32(s.Seconds)/float32(full), 1), 0.6)
	saved := time.Since(a.savedAt) < 2500*time.Millisecond
	flash := u.spring("ring/saved", on(saved), 0.4)
	ring := box{x + 28, y + 27, 170, 170}
	u.ring(ring, 13, 0, 1, t.track, t.track)
	if part > 0.004 {
		u.ring(ring, 13, 0, part, mixInk(t.accent, 0xffffffff, 0.12+0.3*flash), t.accent)
	}
	big := a.st(display, 38, t.text)
	big.even = true
	if flash < 0.99 {
		u.moved(0, -8*flash, 1-flash, func() {
			u.text(clock(s.Seconds), box{ring.x, ring.y + 50, ring.w, 44}, big, middle)
			u.text("of "+clock(full), box{ring.x, ring.y + 95, ring.w, 20}, a.st(medium, 13, t.second), middle)
		})
	}
	if flash > 0.01 {
		u.moved(0, 8*(1-flash), flash, func() {
			u.icon("check", box{ring.x, ring.y + 44, ring.w, 50}, 46, t.accentText)
			u.text("Saved", box{ring.x, ring.y + 97, ring.w, 20}, a.st(semibold, 13.5, t.text), middle)
		})
	}

	left := x + 232
	room := x + w - 28 - left
	dot := box{left + 3, y + 38, 8, 8}
	u.fill(dot.inset(-3, -3), 7, c.fade(0.22))
	u.fill(dot, 4, c)
	u.text(word, box{left + 21, y + 32, room - 21, 20}, a.st(semibold, 13, t.second), startSide)
	head := "Ready when you play"
	if s.Paused {
		head = "Recording is paused"
	} else if s.Game != "" && s.Seconds > 0 {
		head = gameLabel(s.Game)
	} else if word == "Needs attention" {
		head = "Recording stopped"
	}
	u.text(head, box{left, y + 57, room, 34}, a.st(display, 26, t.text), startSide)
	line := "Open a game you added. Recording starts by itself."
	if s.Status != "" {
		line = statusLine(s.Status)
	}
	switch {
	case s.Paused:
		line = "Nothing is recorded until you resume."
	case word == "Ready to save":
		line = "Your game is in the background. Its replay stays ready."
	case word == "Recording":
		line = fmt.Sprintf("Press Alt + F%d in the game to keep the last %s.", s.Config.SaveKey, clock(s.Effective.Seconds))
	case word == "Waiting":
		line = "Open a game you added. Recording starts by itself."
	}
	for i, part := range u.type_.wrap(line, a.st(regular, 13.5, t.second), room) {
		if i < 2 {
			u.text(part, box{left, y + 95 + float32(i)*19, room, 19}, a.st(regular, 13.5, t.second), startSide)
		}
	}
	by := y + tall - 28 - 40
	wide, hint := float32(196), fmt.Sprintf("Alt F%d", s.Config.SaveKey)
	if room < 370 {
		wide, hint = 146, ""
	}
	a.button("home/save", "Save Replay", box{left, by, wide, 40}, buttonLook{kind: mainButton, off: s.Seconds == 0, hint: hint}, func() {
		a.sync(panelRequest{Action: "save"})
	})
	pause, icon := "Pause", "pause"
	if s.Paused {
		pause, icon = "Resume", "play"
	}
	a.button("home/pause", pause, box{left + wide + 10, by, 112, 40}, buttonLook{icon: icon}, func() {
		if s.Paused || s.Seconds == 0 {
			a.sync(panelRequest{Action: "pause"})
			return
		}
		a.confirm("Pause recording?", fmt.Sprintf("This clears the %s that is ready to save.", clock(s.Seconds)), "Pause", false, func() { a.sync(panelRequest{Action: "pause"}) })
	})
	a.button("home/more", "", box{left + wide + 132, by, 40, 40}, buttonLook{icon: "more", name: "More"}, func() {
		at := u.find("home/more").whole
		a.popup("home", at, a.homeMenu(), false)
	})
	return tall
}
func (a *app) homeMenu() []menuItem {
	s := a.state
	test := menuItem{title: "Record a Test Clip…", icon: "record", off: s.Paused, act: func() {
		a.confirm("Record a test clip?", "Switch to a game you added within 90 seconds and stay there for 10 seconds. The test uses your current picture and sound settings. Your replay stays ready.", "Start Test", false, func() { a.sync(panelRequest{Action: "test"}) })
	}}
	if s.Testing {
		test = menuItem{title: "Cancel Test", icon: "close", act: func() { a.sync(panelRequest{Action: "cancelTest"}) }}
	}
	show := "Show Recorder Details"
	if a.details {
		show = "Hide Recorder Details"
	}
	return []menuItem{test, {title: show, icon: "gauge", act: func() {
		a.details = !a.details
		a.cpu, a.mem = a.host.usage(a.state)
	}}}
}

// now lists what is being recorded and how.
func (a *app) now(x, y, w float32) float32 {
	s := a.state
	c := s.Effective
	fps := c.FPS
	if s.EffectiveFPS > 0 {
		fps = s.EffectiveFPS
	}
	sound := "Off"
	if c.AudioKbps > 0 {
		sound = []string{"Everything you hear", "Game only"}[c.Source]
		if c.Mic == 1 {
			sound += ", mic"
		}
	}
	last := saveLine(s.Last)
	if last == "" {
		last = "No clips yet"
	}
	lastNote := ""
	if !strings.HasPrefix(s.Last, "Saved ") {
		lastNote = last
		last = ""
	}
	last = strings.TrimPrefix(last, "Saved ")
	if w < 340 {
		last, _, _ = strings.Cut(last, " in ") // The date matters more than how long it took.
	}
	h := a.heading("Now", x, y, w)
	rows := []row{
		{id: "now/quality", icon: "monitor", tint: 0x3f82f7ff, title: "Picture", value: fmt.Sprintf("%s, %d FPS", optionName(0, c.Height), fps), click: func() { a.part = 0; a.go_(settingsPage) }},
		{id: "now/sound", icon: "wave", tint: 0xe5528dff, title: "Sound", value: sound, click: func() { a.part = 1; a.go_(settingsPage) }},
		{id: "now/length", icon: "timer", tint: 0xe98a2eff, title: "Replay length", value: clock(c.Seconds), click: func() { a.part = 0; a.go_(settingsPage) }},
		{icon: "save", tint: 0x26a477ff, title: "Last save", value: last, note: lastNote},
	}
	return h + a.group(x, y+h, w, rows)
}

func (a *app) newest(x, y, w, tall float32) float32 {
	u, t := a.ui, a.ui.theme
	h := a.heading("Latest clip", x, y, w)
	b := box{x, y + h, w, max(tall-h, 184)}
	if len(a.clips.all) == 0 {
		a.card(b)
		u.icon("film", box{b.x, b.y + b.h/2 - 52, b.w, 40}, 34, t.third)
		u.text("No clips yet", box{b.x + 16, b.y + b.h/2 - 4, b.w - 32, 22}, a.st(semibold, 15, t.text), middle)
		u.text(fmt.Sprintf("Press Alt + F%d while you play.", a.state.Config.SaveKey), box{b.x + 16, b.y + b.h/2 + 19, b.w - 32, 20}, a.st(regular, 13, t.second), middle)
		return h + b.h
	}
	c := a.clips.all[0]
	a.clipPicture(c, b, 16)
	hot := u.spring("home/latest/hot", on(u.hot == "home/latest"), 0.2)
	u.shade(b, 16, 0x00000000, 0x000000d8)
	u.text(c.label(), box{b.x + 18, b.y + b.h - 52, b.w - 90, 20}, a.st(semibold, 15, 0xffffffff), startSide)
	u.text(c.when(), box{b.x + 18, b.y + b.h - 32, b.w - 90, 18}, a.st(medium, 12.5, 0xffffffc8), startSide)
	p := box{b.x + b.w - 62, b.y + b.h - 58, 42, 42}
	u.frost(p, 21, 12, mixInk(0xffffff38, 0xffffff70, hot))
	u.icon("play", box{p.x + 1, p.y, p.w, p.h}, 18, 0xffffffff)
	u.rim(b, 16, 1, 0xffffff30, 0xffffff10)
	u.add(region{id: "home/latest", at: b, focus: true, round: 16, name: "Play latest clip, " + c.label(), click: func() { a.watch(c.name) }})
	return h + b.h
}

// welcome is the first screen: pick a game, nothing else.
func (a *app) welcome(view box) {
	u, t := a.ui, a.ui.theme
	a.scrolled("Home", view, func(top float32) float32 {
		w := min(view.w-64, 520)
		x := view.x + (view.w-w)/2
		y := top + 56
		tile := box{x + (w-76)/2, y, 76, 76}
		u.shadow(tile, 19, 24, 8, t.accent.fade(0.35))
		u.shade(tile, 19, mixInk(t.accent, 0xffffffff, 0.25), t.accent)
		u.icon("play", box{tile.x + 3, tile.y, tile.w, tile.h}, 38, t.onAccent)
		y += 96
		u.text("Add your first game", box{x, y, w, 38}, a.st(display, 28, t.text), middle)
		y += 44
		c := a.state.Config
		y += u.paragraph(fmt.Sprintf("Open your game and it appears here. After that, press Alt + F%d while you play to save the last %s.", c.SaveKey, clock(c.Seconds)), x+30, y, w-60, a.st(regular, bodySize, t.second), middle)
		y += 26
		y += a.runningList(x, y, w)
		y += a.footnote("Only games you add are recorded, and only while you play them. "+a.soundFact(), x, y, w)
		return y - top + 24
	})
}
func (a *app) soundFact() string {
	c := a.state.Config
	s := "Sound is off."
	if c.AudioKbps > 0 && c.Source == 0 {
		s = "Sound includes everything you hear, calls too."
	} else if c.AudioKbps > 0 {
		s = "Only the game's own sound is recorded."
	}
	if c.Mic == 1 && c.AudioKbps > 0 {
		return s + " Your microphone is on."
	}
	return s + " Your microphone is off."
}
