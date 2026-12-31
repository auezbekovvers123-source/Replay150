package main

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// host is everything the interface needs from Windows. Tests provide their own.
type host interface {
	call(panelRequest) panelState
	post(func()) // Runs f on the window's thread, then redraws.
	after(time.Duration, func())
	open(path string) bool
	show(path string) // Selects a file in its folder.
	recycle(path string) error
	folder(start string) string
	running(known []string) []string
	appIcon(path string) *picture
	usage(panelState) (cpu, memory string)
	copyText(string)
	copyFile(path string) bool
	pasteText() string
	window(command string) // minimize, zoom or close.
	command(context.Context, ...string) *exec.Cmd
	speaker() (speaker, error)
	light() bool // Windows uses light apps.
	sound(wav []byte)
}

const (
	homePage = iota
	clipsPage
	gamesPage
	settingsPage
)

var places = []struct{ title, icon string }{{"Home", "house"}, {"Clips", "clips"}, {"Games", "games"}, {"Settings", "gear"}}

const sideWide, barTall = 208, 56

type app struct {
	corner   float32 // Radius of the window, or 0 when it fills the screen.
	sharing  *sharing
	ui       *ui
	host     host
	state    panelState
	page     int
	turn     int // Counts page changes, so each one animates.
	back     float32
	busy     bool
	menu     *menu
	sheet    *sheet
	toast    *toast
	scrolls  map[string]*scroller
	barFrom  float32
	zoomed   bool
	active   bool // The window is in front.
	title    field
	icons    map[string]*picture
	apps     []string // Running apps offered as games.
	game     string   // Open game on the Games page.
	part     int      // Open part of Settings.
	details  bool
	cpu, mem string
	savedAt  time.Time
	closing  bool
	clips    clipsState
	player   watching
	handles  []box // Areas that drag the window.
	polling  bool
}

func newApp(h host, scale float32) *app {
	a := &app{ui: newUI(scale), host: h, scrolls: map[string]*scroller{}, icons: map[string]*picture{}, active: true}
	a.clips.keys = map[string]thumbnailKey{}
	a.setUpPlayer()
	a.state = h.call(panelRequest{})
	sort.Strings(a.state.Games)
	a.dress()
	a.readClips()
	a.resume(a.state.Resume)
	a.follow()
	if len(a.state.Games) == 0 {
		a.apps = h.running(nil)
	}
	return a
}

// dress picks the light or dark colors.
func (a *app) dress() {
	next := &darkTheme
	if l := a.state.Config.Look; l == 1 || l == 2 && a.host.light() {
		next = &lightTheme
	}
	a.ui.theme = next
}

// sync talks to the recorder. It runs every second and after every action.
func (a *app) sync(q panelRequest) bool {
	if a.busy {
		return false
	}
	before := a.state
	r := a.host.call(q)
	sort.Strings(r.Games)
	a.state = r
	a.dress()
	if r.Last != before.Last || r.Folder != before.Folder {
		a.readClips()
		if strings.HasPrefix(r.Last, "Saved ") {
			a.savedAt = time.Now()
			a.host.after(2600*time.Millisecond, func() {})
			a.tell("check", "Replay saved", false)
		} else if strings.HasPrefix(r.Last, "Save failed") {
			a.tell("warning", r.Last, true)
		}
	}
	if len(r.Games) == 0 || a.sheet != nil && a.sheet.title == addTitle {
		a.apps = a.host.running(r.Games)
	}
	if a.game != "" && !contains(r.Games, a.game) {
		a.game = ""
	}
	if a.details && a.page == homePage {
		a.cpu, a.mem = a.host.usage(r)
	}
	if r.Error != "" {
		a.alert(r.Error)
	}
	a.follow()
	return r.Error == ""
}
func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// tick is the once-a-second refresh. A hidden window skips it.
func (a *app) tick() {
	a.sync(panelRequest{})
	a.feedThumbs()
}

func (a *app) go_(page int) {
	if a.player.name != "" {
		a.leavePlayer()
	}
	if page == a.page && page == gamesPage {
		a.game = ""
	}
	a.page = page
	a.turn++
	a.clips.stopPicking()
	if page != clipsPage {
		a.clips.reels.abort()
		a.clips.reels.list = nil // Previews are only worth their memory on the Clips page.
	}
	if page == clipsPage {
		a.readClips()
	}
	if page == gamesPage {
		a.game = ""
	}
}

// change applies one setting at once. A replay in memory is never dropped silently.
func (a *app) change(edit func(*settings)) {
	next := a.state.Config
	edit(&next)
	if next.AudioKbps == 0 {
		next.Mic = 0
	}
	if next == a.state.Config {
		return
	}
	run := func() {
		base := a.state.Config
		next := base
		edit(&next)
		if next.AudioKbps == 0 {
			next.Mic = 0
		}
		a.sync(panelRequest{Action: "apply", Base: base, Next: next})
	}
	if next.recording() != a.state.Config.recording() && a.state.Seconds > 0 {
		a.confirm("Start a new replay?", fmt.Sprintf("This change clears the %s that is ready to save. Your saved clips stay.", clock(a.state.Seconds)), "Change", false, run)
		return
	}
	run()
}

func clock(s int) string { return fmt.Sprintf("%d:%02d", s/60, s%60) }

// gamePicture is the game's own icon, or its first letter on a tile.
func (a *app) gamePicture(path string) *picture {
	p, seen := a.icons[path]
	if !seen {
		p = a.host.appIcon(path)
		a.icons[path] = p
	}
	return p
}
func (a *app) drawGame(path string, b box) {
	if p := a.gamePicture(path); p != nil {
		a.ui.image(p, b, 0, 0, true)
		return
	}
	hues := []ink{0x4f8cffff, 0xb868ffff, 0xff7a59ff, 0x2fb98aff, 0xe85c9aff, 0xd99a1cff}
	name := gameLabel(path)
	n := 0
	for _, r := range name {
		n += int(r)
	}
	c := hues[n%len(hues)]
	a.ui.shade(b, b.w*0.25, mixInk(c, 0xffffffff, 0.18), mixInk(c, 0x000000ff, 0.12))
	letter := "?"
	if name != "" {
		letter = string([]rune(name)[:1])
	}
	a.ui.text(letter, b, a.st(display, b.w*0.5, 0xffffffff), middle)
}

// mood is the recorder's state in one word and a color.
func (a *app) mood() (word string, c ink) {
	t, s := a.ui.theme, a.state
	head, _, _ := strings.Cut(s.Status, " | ")
	switch {
	case s.Paused:
		return "Paused", t.yellow
	case strings.HasPrefix(head, "Capture stopped"), strings.HasPrefix(head, "Capture failed"), strings.HasPrefix(head, "No frames"):
		return "Needs attention", t.red
	case head == "Game + audio", head == "Game only":
		return "Recording", t.red
	case s.Seconds > 0:
		return "Ready to save", t.green
	case len(s.Games) == 0:
		return "Not set up", t.third
	}
	return "Waiting", t.third
}

// frame draws the whole window. It returns true while something is moving.
func (a *app) frame(w, h float32) bool {
	u := a.ui
	for i := 0; i < 3; i++ { // Hover can change what is drawn, so settle it first.
		u.begin(w, h)
		a.handles = a.handles[:0]
		a.window()
		if !u.end() {
			break
		}
	}
	a.settlePlayer()
	a.feedThumbs()
	for _, s := range u.springs {
		if s.at != s.goal || s.speed != 0 {
			return true
		}
	}
	return false
}

func (a *app) window() {
	u, t := a.ui, a.ui.theme
	u.shade(box{0, 0, u.w, u.h}, 0, t.backTop, t.back)
	if a.player.name != "" && a.player.large {
		a.theater()
	} else {
		view := box{sideWide + 12, 0, u.w - sideWide - 12, u.h}
		a.handles = append(a.handles, box{0, 0, u.w, barTall}, box{0, 0, sideWide, u.h})
		key := fmt.Sprintf("page/%d", a.turn)
		k := u.enter(key, 0, 1, 0.3)
		if a.turn == 0 {
			k = 1
		}
		u.within(view, func() {
			u.moved(0, (1-k)*14, k, func() {
				switch {
				case a.player.name != "":
					a.playerPage(view)
				case a.page == homePage:
					a.homePage(view)
				case a.page == clipsPage:
					a.clipsPage(view)
				case a.page == gamesPage:
					a.gamesPage(view)
				default:
					a.settingsPage(view)
				}
			})
		})
		a.sidebar()
	}
	a.drawToast()
	a.drawSheet()
	a.drawMenu()
	if a.sheet != nil && a.sheet.open || a.menu != nil && a.menu.open {
		a.lights() // The window can always be closed or moved.
	}
	if a.corner > 0 { // A fine edge separates the window from what is behind it.
		edge := ink(0xffffff2e)
		if !t.dark {
			edge = 0x00000030
		}
		u.line(box{0, 0, u.w, u.h}, a.corner, 1, edge)
	}
}

func (a *app) lights() {
	u, t := a.ui, a.ui.theme
	over := strings.HasPrefix(u.hot, "window/")
	for i, l := range []struct {
		id, icon, name string
		c              ink
	}{{"close", "close", "Close", 0xff5f57ff}, {"minimize", "minus", "Minimize", 0xfebc2eff}, {"zoom", "plus", "Enlarge window", 0x28c840ff}} {
		b := box{26 + float32(i)*21, 26, 13, 13}
		c := l.c
		if !a.active && !over {
			c = mixInk(t.sidebar, t.text, 0.2)
		}
		id := "window/" + l.id
		if u.held == id {
			c = mixInk(c, 0x000000ff, 0.25)
		}
		u.fill(b, 6.5, c)
		u.line(b, 6.5, 1, 0x00000026)
		if over {
			u.icon(l.icon, b, 9, 0x000000a0)
		}
		u.add(region{id: id, at: b.inset(-4, -7), name: l.name + ", button", click: func() { a.host.window(l.id) }})
	}
}

func (a *app) sidebar() {
	u, t := a.ui, a.ui.theme
	b := box{sideInset, sideInset, sideWide - 6, u.h - 2*sideInset}
	u.shadow(b, sideRound, 20, 4, t.shadow.fade(0.7))
	u.shade(b, sideRound, t.sideTint, t.sidebar)
	u.rim(b, sideRound, 1, t.rimTop, t.rimLow)
	a.lights()
	u.image(logo(), box{b.x + 14, 54, 28, 28}, 0, 0, true)
	u.text("PlayItBack", box{b.x + 48, 54, b.w - 56, 28}, a.st(semibold, 15, t.text), startSide)
	y := float32(98)
	spot := u.spring("side/at", float32(a.page), 0.3)
	u.fill(box{b.x + 8, y + spot*40, b.w - 16, 36}, 9, t.hover)
	for i, p := range places {
		id := "side/" + p.title
		at := box{b.x + 8, y + float32(i)*40, b.w - 16, 36}
		hot := u.spring(id+"/hot", on(u.hot == id && i != a.page), 0.18)
		u.fill(at, 9, t.hover.fade(hot*0.6))
		c, tc, w := t.second, t.text, medium
		if i == a.page {
			c, w = t.accentText, semibold
		}
		u.icon(p.icon, box{at.x + 10, at.y, 20, at.h}, 19, c)
		u.text(p.title, box{at.x + 40, at.y, at.w - 50, at.h}, a.st(w, bodySize, tc), startSide)
		if i == clipsPage && len(a.clips.all) > 0 {
			st := a.st(medium, 12, t.third)
			u.text(fmt.Sprint(len(a.clips.all)), box{at.x, at.y, at.w - 12, at.h}, st, endSide)
		}
		state := ""
		if i == a.page {
			state = ", selected"
		}
		u.add(region{id: id, at: at, focus: true, round: 11, name: p.title + ", page" + state, click: func() { a.go_(i) }})
	}
	// The recorder at a glance, on every page.
	s := a.state
	if up := s.Update; up.Stage == "available" || up.Stage == "ready" || up.Stage == "downloading" {
		label := "Update to " + strings.TrimPrefix(up.Tag, "v")
		if up.Stage == "downloading" {
			label = "Downloading " + up.percent()
		}
		a.button("side/update", label, box{b.x + 8, b.y + b.h - 120, b.w - 16, 34}, buttonLook{small: true, icon: "download"}, a.showUpdate)
	}
	word, c := a.mood()
	foot := box{b.x + 8, b.y + b.h - 78, b.w - 16, 70}
	u.fill(foot, 13, t.hover.fade(0.7))
	dot := box{foot.x + 13, foot.y + 17, 8, 8}
	u.fill(dot.inset(-3, -3), 7, c.fade(0.22))
	u.fill(dot, 4, c)
	u.text(word, box{foot.x + 30, foot.y + 11, foot.w - 38, 20}, a.st(semibold, 13, t.text), startSide)
	st := a.st(medium, 12, t.second)
	st.even = true
	u.text(clock(s.Seconds)+" of "+clock(s.Effective.Seconds), box{foot.x + 13, foot.y + 39, 120, 18}, st, startSide)
	u.text(fmt.Sprintf("Alt F%d", s.Config.SaveKey), box{foot.x, foot.y + 39, foot.w - 13, 18}, a.st(medium, 12, t.third), endSide)
}

// heading that shrinks into a glass bar as the page scrolls.
func (a *app) page_(id, name string, view box, tools func(right, cy float32), body func(x, y, w float32) float32) {
	u, t := a.ui, a.ui.theme
	wide := min(view.w-48, 980)
	x := view.x + (view.w-wide)/2 - 4
	a.scrolled(id, view, func(top float32) float32 {
		u.text(name, box{x + 2, top + 20, wide * 0.6, 40}, a.st(display, 30, t.text), startSide)
		return 78 + body(x, top+78, wide) + 28
	})
	at := a.scroll(id).at
	k := min(max((at-14)/26, 0), 1)
	if k > 0 {
		bar := box{view.x, 0, view.w, barTall}
		u.moved(0, 0, 1, func() {
			o := bar
			u.frostBar(o, k)
			u.text(name, box{x + 2, 0, o.w, o.h}, a.st(semibold, 16, t.text.fade(k)), startSide)
			u.fill(box{o.x, o.h - 1, o.w, 1}, 0, t.hair.fade(k))
		})
	}
	if tools != nil {
		tools(x+wide, 40-12*k)
	}
}

func (u *ui) frostBar(b box, k float32) {
	o := u.place(frostShape, b, 0)
	o.s, o.from = 18*u.scale, u.theme.bar
	o.to = o.from
	if k < 0.99 || u.alpha < 0.99 {
		o.kind, o.from = fillShape, o.from.fade(k*u.alpha)
		o.to = o.from
	}
	u.push(o, 0)
}

// keyDown handles window-wide shortcuts after the focused control.
func (a *app) keyDown(k int, ctrl, shift bool) {
	u := a.ui
	if a.menu != nil && a.menu.open {
		u.keys = true
		a.menuKey(k)
		return
	}
	if k == keyEscape {
		switch {
		case a.sheet != nil && a.sheet.open:
			a.closeSheet()
		case a.player.name != "":
			a.playerBack()
		case a.game != "":
			a.game = ""
			a.turn++
		case a.clips.picking:
			a.clips.stopPicking()
		}
		return
	}
	if a.page == clipsPage && a.player.name == "" && (a.sheet == nil || !a.sheet.open) {
		if ctrl && k == 'A' && len(a.clips.shown) > 0 {
			a.pickAll()
			return
		}
		if k == keyDelete && a.clips.picking {
			a.removePicked()
			return
		}
	}
	if ctrl && k == 'C' && a.player.name != "" && (a.sheet == nil || !a.sheet.open) {
		a.sharePlayer()
		return
	}
	if a.player.name != "" && (a.sheet == nil || !a.sheet.open) && !u.typing() && !(k == keySpace && u.keys && u.find(u.aim) != nil) && a.playerKey(k) {
		return
	}
	if u.keyDown(k, ctrl, shift) {
		return
	}
	if a.sheet != nil && a.sheet.open {
		if k == keyEnter && a.sheet.ok != "" && !a.sheet.danger {
			a.accept()
		}
		return
	}
	if ctrl && k >= '1' && k <= '4' {
		a.go_(k - '1')
	} else if ctrl && k == keyComma {
		a.go_(settingsPage)
	}
	s := a.scroll(places[a.page].title)
	switch k {
	case keyPageDown:
		s.goal += s.view.h * 0.85
	case keyPageUp:
		s.goal -= s.view.h * 0.85
	case keyHome:
		s.goal = 0
	case keyEnd:
		s.goal = s.tall
	case keyDown:
		s.goal += 60
	case keyUp:
		s.goal -= 60
	}
}

// dragsWindow reports whether empty space at a point moves the window.
func (a *app) dragsWindow(x, y float32) bool {
	u := a.ui
	for i := len(u.regions) - 1; i >= 0; i-- {
		if r := u.regions[i]; r.at.has(x, y) && (r.click != nil || r.press != nil || r.double != nil) {
			return false
		}
	}
	for _, b := range a.handles {
		if b.has(x, y) {
			return true
		}
	}
	return false
}
func (a *app) close() {
	a.clips.abort()
	a.player.close()
}
