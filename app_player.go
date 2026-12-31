package main

import (
	"context"
	"sync/atomic"
	"time"
)

const stripFrames = 12

// watching is the open clip. The player itself decodes in a separate process.
type watching struct {
	player
	name         string
	large        bool // Fills the whole screen.
	asked        bool // Start once the picture size is known.
	want         [2]int
	pic          *picture
	gen          int  // Counts every picture shown.
	real, jumped int  // Counts decoded pictures, now and at the last jump.
	glance       int  // The reel picture on screen, or -1.
	still        bool // A sharp picture is being read while dragging.
	stillAt      float64
	sharpAt      float64 // Where the sharp picture on screen is from, while dragging.
	stillFree    chan struct{}
	stillStop    context.CancelFunc
	waiting      atomic.Bool
	mic          bool
	dragging     bool
	resume       bool
	dragAt       float64
	lastSeek     time.Time
	seekAt       float64
	pendingSeek  bool
	cut          bool // The trim tool is open.
	start, end   float64
	strip        [stripFrames]*picture
	saving       bool
}

func (a *app) setUpPlayer() {
	p := &a.player
	p.glance = -1
	p.player.volume = 80
	p.player.sound = a.host.speaker
	p.player.command = a.host.command
	p.player.notify = func() {
		if !p.waiting.Swap(true) { // At most one picture waits for the window.
			a.host.post(func() {
				p.waiting.Store(false)
				a.takePicture()
			})
		}
	}
}
func (a *app) takePicture() {
	p := &a.player
	if p.name == "" {
		return
	}
	p.look(func(pix []byte, w, h int) {
		p.real++
		if !p.dragging { // The pointer decides what shows while it is down.
			a.showPicture(pix, w, h)
		}
	})
	state, paused, at, length := p.status()
	if state == playReady && p.end == 0 {
		p.end = length
	}
	if state == playReady {
		a.reel(p.name, length) // Once playing, so it never delays the start.
	}
	if state == playFailed {
		reason := p.failure().Error()
		a.leavePlayer()
		a.turn++
		a.alert(reason + " You can try it in another player from its menu.")
		return
	}
	if p.pendingSeek && p.real != p.jumped {
		a.seekSoon(p.seekAt)
	}
	if p.cut && state == playReady && !paused && !p.dragging && at >= p.end {
		p.pause(true)
	}
}

func (a *app) showPicture(pix []byte, w, h int) {
	p := &a.player
	if p.pic == nil || p.pic.w != w || p.pic.h != h {
		p.pic = newPicture(w, h)
	}
	copy(p.pic.pix, pix)
	p.gen++
	p.glance = -1
}

// peek shows a place at once from the reel. The sharp picture follows.
func (a *app) peek(at float64) {
	p := &a.player
	key, _ := a.clipKey(p.name)
	r := a.clips.reels.get(key)
	i := r.at(at)
	if i < 0 || i == p.glance || p.dragging && p.glance < 0 && at == p.sharpAt || p.want[0] < 32 || p.want[1] < 32 {
		return
	}
	if p.pic == nil || p.pic.w != p.want[0] || p.pic.h != p.want[1] {
		p.pic = newPicture(p.want[0], p.want[1])
	}
	r.draw(i, p.pic)
	p.gen++
	p.glance = i
}

// sharpen reads the exact picture once a dragging pointer rests.
func (a *app) sharpen(at float64) {
	p := &a.player
	p.stillAt = at
	name := p.name
	a.host.after(70*time.Millisecond, func() {
		key, _ := a.clipKey(name)
		if p.name != name || !p.dragging || p.stillAt != at || p.still || key.path == "" {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		free := make(chan struct{})
		p.still, p.stillStop, p.stillFree = true, cancel, free
		_, _, _, length := p.status()
		w, h, last := p.want[0], p.want[1], length-0.15
		go func() {
			t := decodeStill(ctx, key, max(min(at, last), 0), w, h, a.host.command)
			cancel()
			close(free)
			a.host.post(func() {
				if p.stillFree != free {
					return
				}
				p.still = false
				if p.name != name || !p.dragging {
					return
				}
				if p.stillAt != at {
					a.sharpen(p.stillAt)
				} else if t.pic != nil {
					a.showPicture(t.pixels, w, h)
					p.sharpAt = at
				}
			})
		}()
	})
}

// seekSoon follows repeated jumps without queueing up work: the next decoder
// waits until the last one has shown its picture.
func (a *app) seekSoon(at float64) {
	p := &a.player
	p.seekAt = at
	a.peek(at)
	if a.seeking() {
		p.pendingSeek = true
		return
	}
	p.pendingSeek, p.jumped, p.lastSeek = false, p.real, time.Now()
	p.seek(at)
}
func (a *app) seeking() bool {
	p := &a.player
	return p.real == p.jumped && time.Since(p.lastSeek) < 700*time.Millisecond
}

// place is the position to show, which can be ahead of the decoder.
func (p *watching) place() (at, length float64) {
	_, _, at, length = p.status()
	if p.dragging {
		at = p.dragAt
	} else if p.pendingSeek {
		at = min(p.seekAt, length)
	}
	return at, length
}
func (a *app) watch(name string) {
	if a.player.name != "" {
		a.leavePlayer()
	}
	if _, err := panelClip(a.state.Folder, name); err != nil {
		a.alert(err.Error())
		a.readClips()
		return
	}
	p := &a.player
	p.name, p.asked = name, true
	a.page = clipsPage
	a.turn++
	a.ui.aim = ""
}
func (a *app) leavePlayer() {
	p := &a.player
	p.close()
	if p.stillStop != nil {
		p.stillStop()
		<-p.stillFree
	}
	if p.large {
		a.host.window("normal")
	}
	p.name, p.large, p.asked, p.pic, p.mic, p.dragging, p.pendingSeek = "", false, false, nil, false, false, false
	p.cut, p.start, p.end, p.strip, p.want = false, 0, 0, [stripFrames]*picture{}, [2]int{}
	p.still, p.stillStop, p.stillFree, p.glance = false, nil, nil, -1
}
func (a *app) playerBack() {
	p := &a.player
	switch {
	case p.large:
		a.fill()
	case p.cut:
		p.cut = false
	default:
		a.leavePlayer()
		a.turn++
	}
}
func (a *app) fill() {
	p := &a.player
	p.large = !p.large
	p.cut = false
	if p.large {
		a.host.window("full")
	} else {
		a.host.window("normal")
	}
}

// settlePlayer runs after a frame, when the picture's size on screen is known.
func (a *app) settlePlayer() {
	p := &a.player
	if p.name == "" || p.want[0] < 32 || p.want[1] < 32 {
		return
	}
	if p.asked {
		p.asked = false
		path, err := panelClip(a.state.Folder, p.name)
		if err != nil {
			return
		}
		p.open(path, p.want[0], p.want[1])
		return
	}
	p.mu.Lock()
	same := p.w == p.want[0] && p.h == p.want[1]
	p.mu.Unlock()
	if want := p.want; !same && p.ready() { // Wait until the window stops changing.
		a.host.after(250*time.Millisecond, func() {
			p.mu.Lock()
			due := p.want == want && (p.w != want[0] || p.h != want[1])
			p.mu.Unlock()
			if due && p.ready() {
				p.resize(want[0], want[1])
			}
		})
	}
}

func (a *app) stage(b box, r float32) {
	u, p := a.ui, &a.player
	u.fill(b, r, 0x000000ff)
	p.want = [2]int{int(u.snap(b.x+u.dx+b.w) - u.snap(b.x+u.dx)), int(u.snap(b.y+u.dy+b.h) - u.snap(b.y+u.dy))}
	if p.pic != nil {
		u.image(p.pic, b, r, p.gen, false)
	} else if t, _ := a.thumb(p.name); t != nil { // The preview stands in until the first picture.
		u.image(t, b, r, 0, true)
	}
	if _, paused, _, _ := p.status(); paused && !p.dragging && p.ready() && !p.cut {
		c := box{b.x + b.w/2 - 34, b.y + b.h/2 - 34, 68, 68}
		k := u.enter("stage/paused", 0, 1, 0.22)
		u.moved(0, 0, k, func() {
			u.fill(c, 34, 0x00000088)
			u.rim(c, 34, 1, 0xffffff40, 0xffffff14)
			u.icon("play", box{c.x + 2, c.y, c.w, c.h}, 30, 0xffffffff)
		})
	}
	u.add(region{id: "stage", at: b, click: a.playPause, double: func() { a.playPause(); a.fill() }, name: "Video"})
}
func (a *app) playPause() {
	p := &a.player
	state, paused, at, _ := p.status()
	if state != playReady && state != playEnded {
		return
	}
	if p.cut && (paused || state == playEnded) && at >= p.end-0.1 {
		p.pause(false)
		p.seek(p.start)
		return
	}
	p.pause(!paused)
}
func (a *app) skip(by float64) {
	if p := &a.player; p.ready() {
		at, length := p.place()
		if p.pendingSeek || a.seeking() {
			at = p.seekAt // Repeated presses add up.
		}
		a.seekSoon(min(max(at+by, 0), length))
	}
}

func (a *app) playerKey(k int) bool {
	p := &a.player
	switch k {
	case keySpace:
		a.playPause()
	case keyLeft:
		a.skip(-5)
	case keyRight:
		a.skip(5)
	case 'F':
		a.fill()
	case 'M':
		p.level(p.volume, !p.muted)
	case keyDelete:
		if !p.large {
			a.remove(a.clip(p.name))
		}
	case keyF2:
		if !p.large {
			a.rename(a.clip(p.name))
		}
	default:
		return false
	}
	return true
}

// drag starts and ends a scrub. Playback pauses meanwhile.
func (a *app) drag(at float64, done bool) {
	p := &a.player
	if !p.ready() {
		return
	}
	if !p.dragging {
		_, paused, _, _ := p.status()
		p.dragging, p.resume, p.sharpAt = true, !paused, -1
		p.pause(true)
	}
	p.dragAt = at
	a.peek(at)
	if !done {
		a.sharpen(at)
		return
	}
	p.dragging, p.pendingSeek = false, false
	if p.resume {
		p.pause(false)
	}
	p.jumped, p.lastSeek, p.seekAt = p.real, time.Now(), at
	p.seek(at)
}
func timeLabel(v float64) string { return clock(int(v + 0.05)) }

func (a *app) playerPage(view box) {
	u, t, p := a.ui, a.ui.theme, &a.player
	c := a.clip(p.name)
	x, w := view.x+8, view.w-32
	a.button("player/back", "Clips", box{x - 4, 14, 86, 32}, buttonLook{kind: bareButton, icon: "left", small: true}, func() { a.leavePlayer(); a.turn++ })
	right := x + w
	tool := func(id, icon, name string, look buttonLook, click func()) {
		right -= 36
		look.icon, look.name, look.kind = icon, name, bareButton
		a.button(id, "", box{right, 12, 36, 36}, look, click)
		right -= 4
	}
	tool("player/more", "more", "More", buttonLook{}, func() { a.popup("more", u.find("player/more").whole, a.clipMenu(c), true) })
	look := buttonLook{off: !p.ready()}
	if p.cut {
		look.tint = t.accentText
	}
	tool("player/trim", "scissors", "Trim", look, func() {
		p.cut = !p.cut
		if _, _, _, length := p.status(); p.end == 0 {
			p.end = length
		}
	})
	tool("player/copy", "copy", "Copy for Discord", buttonLook{off: a.sharing != nil}, a.sharePlayer)
	love, tint := "heartline", ink(0)
	if c.Favorite {
		love, tint = "heart", 0xff5f78ff
	}
	tool("player/love", love, "Favorite", buttonLook{tint: tint}, func() { a.favorite(c) })
	mid := box{x + 90, 8, right - x - 100, 22}
	u.text(c.label(), mid, a.st(semibold, 15, t.text), middle)
	u.text(c.when(), box{mid.x, 29, mid.w, 17}, a.st(regular, 12, t.second), middle)

	const foot = 112
	room := box{x, barTall + 4, w, view.h - barTall - 4 - foot}
	b := room
	if b.w/b.h > 16.0/9 {
		b.w = room.h * 16 / 9
	} else {
		b.h = room.w * 9 / 16
	}
	b.x += (room.w - b.w) / 2
	b.y += (room.h - b.h) / 2
	u.shadow(b, 16, 24, 8, t.shadow)
	a.stage(b, 16)
	low := box{x, view.h - foot + 6, w, foot - 18}
	if p.cut {
		a.trimBar(low)
		return
	}
	a.transport(low, false)
}

// transport is the seek bar and playback buttons.
func (a *app) transport(b box, film bool) {
	u, t, p := a.ui, a.ui.theme, &a.player
	state, paused, _, _ := p.status()
	at, length := p.place()
	text, kind := t.second, bareButton
	if film {
		text, kind = 0xffffffd0, filmButton
	}
	st := a.st(medium, 12.5, text)
	st.even = true
	total := max(length, 0.01)
	if length == 0 {
		length = float64(a.clip(p.name).Seconds)
	}
	line := box{b.x, b.y, b.w, 26}
	u.text(timeLabel(at), box{line.x, line.y, 46, line.h}, st, startSide)
	u.text("−"+timeLabel(max(length-at, 0)), box{line.x + line.w - 50, line.y, 50, line.h}, st, endSide)
	a.slide("player/seek", "Position", box{line.x + 54, line.y, line.w - 112, line.h}, float32(at/total), film, float32(5/total), func(v float32, done bool) { a.drag(float64(v)*total, done) })

	off := state != playReady && state != playEnded
	y := b.y + 36
	mid := b.x + b.w/2
	face, name := "pause", "Pause"
	if paused || off {
		face, name = "play", "Play"
	}
	play := buttonLook{kind: mainButton, icon: face, name: name, off: off}
	if film {
		play.kind = filmButton
	}
	a.button("player/play", "", box{mid - 23, y, 46, 46}, play, a.playPause)
	a.button("player/skipback", "", box{mid - 77, y + 4, 38, 38}, buttonLook{kind: kind, icon: "back", name: "Back 5 seconds", off: off}, func() { a.skip(-5) })
	a.button("player/skipahead", "", box{mid + 39, y + 4, 38, 38}, buttonLook{kind: kind, icon: "ahead", name: "Forward 5 seconds", off: off}, func() { a.skip(5) })

	icon := "sound"
	if p.muted || p.volume == 0 {
		icon = "mute"
	}
	a.button("player/mute", "", box{b.x - 6, y + 5, 36, 36}, buttonLook{kind: kind, icon: icon, name: "Mute"}, func() { p.level(p.volume, !p.muted) })
	loud := float32(p.volume) / 100
	if p.muted {
		loud = 0
	}
	a.slide("player/volume", "Volume", box{b.x + 36, y + 10, 92, 26}, loud, film, 0.1, func(v float32, _ bool) { p.level(int(v*100+0.5), false) })

	grow, tip := "expand", "Full screen"
	if p.large {
		grow, tip = "shrink", "Leave full screen"
	}
	a.button("player/fill", "", box{b.x + b.w - 32, y + 5, 36, 36}, buttonLook{kind: kind, icon: grow, name: tip}, a.fill)
	if p.dual() { // Clips with a separate microphone track.
		label := "Game sound"
		if p.mic {
			label = "Microphone"
		}
		spot := box{b.x + b.w - 160, y + 7, 122, 32}
		a.button("player/track", label, spot, buttonLook{kind: kind, icon: "wave", small: true}, func() {
			set := func(mic bool) func() {
				return func() { p.mic = mic; p.useTrack(int(on(mic))) }
			}
			a.popup("track", spot, []menuItem{{title: "Game Sound", checked: !p.mic, act: set(false)}, {title: "Microphone", checked: p.mic, act: set(true)}}, true)
		})
	}
}
func (p *watching) dual() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.facts.tracks >= 2 }

// theater fills the screen. The controls float on glass and leave while you watch.
func (a *app) theater() {
	u, p := a.ui, &a.player
	u.fill(box{0, 0, u.w, u.h}, 0, 0x000000ff)
	b := box{0, 0, u.w, u.h}
	if b.w/b.h > 16.0/9 {
		b.w = b.h * 16 / 9
	} else {
		b.h = b.w * 9 / 16
	}
	b.x, b.y = (u.w-b.w)/2, (u.h-b.h)/2
	a.stage(b, 0)
	wide := min(u.w-60, 720)
	bar := box{(u.w - wide) / 2, u.h - 136, wide, 112}
	_, paused, _, _ := p.status()
	show := paused || p.dragging || u.keys || bar.has(u.x, u.y) || time.Since(u.lastMove) < 2500*time.Millisecond
	k := u.spring("theater", on(show), 0.3)
	if k < 0.02 {
		return
	}
	u.moved(0, (1-k)*20, k, func() {
		u.frost(bar, 26, 26, 0x1c1e2299)
		if show {
			u.add(region{id: "theater/bar", at: bar, press: func(_, _ float32) {}})
		}
		a.transport(bar.inset(22, 12), true)
	})
}

// Trimming.

// readStrip fills the film strip from the reel as it arrives.
func (a *app) readStrip() {
	p := &a.player
	key, _ := a.clipKey(p.name)
	r := a.clips.reels.get(key)
	for i := range p.strip {
		if p.strip[i] != nil || r == nil {
			continue
		}
		if n := r.share((float64(i) + 0.5) / stripFrames); n >= 0 {
			p.strip[i] = newPicture(160, 90)
			r.draw(n, p.strip[i])
		}
	}
}
func (a *app) trimBar(b box) {
	u, t, p := a.ui, a.ui.theme, &a.player
	at, length := p.place()
	a.readStrip()
	const grip = 15
	film := box{b.x + grip, b.y - 6, b.w - 2*grip, 50}
	frame := film.w / stripFrames
	u.fill(film, 6, 0x0b0c0eff)
	u.within(film, func() {
		for i, pic := range p.strip {
			if pic != nil {
				k := u.enter("strip/"+string(rune('a'+i)), 0, 1, 0.3)
				u.moved(0, 0, k, func() { a.cover(pic, box{film.x + float32(i)*frame, film.y, frame + 1, film.h}, 0) })
			}
		}
	})
	length = max(length, 0.01)
	where := func(v float64) float32 { return film.x + film.w*float32(min(max(v/length, 0), 1)) }
	x0, x1 := where(p.start), where(p.end)
	u.fill(box{film.x, film.y, x0 - film.x, film.h}, 0, t.back.fade(0.72))
	u.fill(box{x1, film.y, film.x + film.w - x1, film.h}, 0, t.back.fade(0.72))
	const gold = ink(0xffd23fff)
	u.line(box{x0 - grip, film.y - 3, x1 - x0 + 2*grip, film.h + 6}, 9, 3, gold)
	for i, x := range []float32{x0 - grip, x1} {
		g := box{x, film.y - 3, grip, film.h + 6}
		u.fill(g, 5, gold)
		u.icon([]string{"left", "right"}[i], g, 12, 0x3a2b00ff)
	}
	if at >= p.start && at <= p.end {
		mark := box{where(at) - 1.5, film.y - 5, 3, film.h + 10}
		u.shadow(mark, 1.5, 4, 0, 0x00000090)
		u.fill(mark, 1.5, 0xffffffff)
	}
	time_ := func(x float32) float64 { return float64(min(max((x-film.x-u.dx)/film.w, 0), 1)) * length }
	u.add(region{id: "trim/film", at: film, press: func(x, _ float32) { a.drag(time_(x), false) }, drag: func(x, _ float32) { a.drag(time_(x), false) }, release: func() { a.drag(time_(u.x), true) }})
	least := min(1, length)
	for i, name := range []string{"Start", "End"} {
		set := func(v float64, done bool) {
			if i == 0 {
				p.start = min(max(v, 0), p.end-least)
				v = p.start
			} else {
				p.end = max(min(v, length), p.start+least)
				v = p.end - 0.05
			}
			a.drag(v, false)
			if done {
				p.resume = false
				a.drag(v, true)
			}
		}
		now := []float64{p.start, p.end}[i]
		x := []float32{x0 - grip, x1}[i]
		u.add(region{id: "trim/" + name, at: box{x - 6, film.y - 6, grip + 12, film.h + 12}, whole: box{}, focus: true, cursor: resizeCursor, name: name + " of the trimmed copy, " + timeLabel(now), round: 6,
			press: func(_, _ float32) {}, drag: func(x, _ float32) {
				if i == 0 {
					x += grip / 2
				} else {
					x -= grip / 2
				}
				set(time_(x), false)
			}, release: func() {
				if p.dragging {
					set([]float64{p.start, p.end}[i], true)
				}
			}, key: func(k int, _, shift bool) bool {
				by := 0.5
				if shift {
					by = 0.1
				}
				if k == keyLeft {
					set(now-by, true)
				} else if k == keyRight {
					set(now+by, true)
				} else {
					return false
				}
				return true
			}})
	}
	y := b.y + 57
	st := a.st(medium, 13, t.second)
	st.even = true
	u.text(timeLabel(p.start)+" to "+timeLabel(p.end), box{b.x, y - 1, 200, 20}, a.styled(st, t.text, semibold), startSide)
	u.text(clock(int(p.end-p.start+0.5))+" long. Cuts land close to these points.", box{b.x, y + 17, b.w - 480, 18}, a.st(regular, 12.5, t.second), startSide)
	label := "Save as New Clip"
	if p.saving {
		label = "Saving…"
	}
	a.button("trim/save", label, box{b.x + b.w - 160, y, 160, 36}, buttonLook{kind: mainButton, off: p.saving}, a.saveTrim)
	a.button("trim/copy", "Copy for Discord", box{b.x + b.w - 312, y, 144, 36}, buttonLook{off: a.sharing != nil}, a.sharePlayer)
	a.button("trim/cancel", "Cancel", box{b.x + b.w - 396, y, 76, 36}, buttonLook{}, func() { p.cut = false })
	_, paused, _, _ := p.status()
	face, name := "pause", "Pause"
	if paused {
		face, name = "play", "Play"
	}
	a.button("trim/play", "", box{b.x + b.w - 440, y, 36, 36}, buttonLook{icon: face, name: name}, a.playPause)
}
func (a *app) styled(s style, c ink, w weight) style { s.color, s.weight = c, w; return s }

// sharePlayer copies the open clip, or the chosen part while trimming.
func (a *app) sharePlayer() {
	p := &a.player
	start, end := 0.0, 0.0
	if p.cut {
		start, end = p.start, p.end
	}
	a.share(a.clip(p.name), start, end)
}

func (a *app) saveTrim() {
	p := &a.player
	if a.busy {
		return
	}
	q := panelRequest{Action: "trim", Base: settings{Folder: a.state.Config.Folder}, Name: p.name, Start: p.start, End: p.end}
	a.busy, p.saving = true, true // The recorder answers one request at a time.
	go func() {
		r := a.host.call(q)
		a.host.post(func() {
			a.busy, p.saving = false, false
			if r.Error != "" {
				a.alert(r.Error)
				return
			}
			p.cut = false
			a.tell("check", "Saved as a new clip", false)
			a.readClips()
		})
	}()
}
