package main

import (
	"context"
	"fmt"
	"os/exec"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	pictureReady = 0x8001 // Posted by the player when a new picture can be drawn.
	playHint     = "Space: play or pause. Arrows: skip 5 s. F: enlarge."
)

type playback struct {
	player
	waiting            atomic.Bool // A picture message is already on its way.
	position, duration int64       // 100 ns units, like the seek bar and trim fields expect.
	mic, dragging      bool
	started            bool
	name               string
}

func (d *desk) setUpPlayer() {
	p := &d.playback
	p.volume = 80
	p.sound = openSpeaker
	p.command = func(ctx context.Context, args ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, engine, args...)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x4000} // Below normal, so a game goes first.
		return c
	}
	p.notify = func() {
		if !p.waiting.Swap(true) {
			win("PostMessageW", d.w, pictureReady, 0, 0)
		}
	}
}
func (p *playback) dual() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.facts.tracks >= 2 }
func (p *playback) skipTo(t int64) {
	p.position = min(max(t, 0), p.duration)
	p.seek(float64(p.position) / 1e7)
}
func mediaLabel(t int64) string { s := t / 10000000; return fmt.Sprintf("%d:%02d", s/60, s%60) }

// Player controls work only while a clip is open.
func (d *desk) playerState() {
	p := &d.playback
	open := p.ready()
	d.enable(open, 141, 142, 150, 151, 152)
	if track := d.clipMain && open && p.dual(); track != d.clipTrack {
		d.clipTrack = track
		d.reveal(2)
	}
}
func (d *desk) stopPlayback() {
	p := &d.playback
	p.close()
	p.position, p.duration, p.mic, p.dragging, p.started, p.name = 0, 0, false, false, false, ""
	send(d.controls[150], 0x405, 1, 0)
	d.playerState()
	d.text(62, "Play")
	d.text(147, "")
	win("InvalidateRect", d.controls[140], 0, 0)
}
func (d *desk) pollPlayback() {
	p := &d.playback
	state, paused, at, length := p.status()
	switch state {
	case playIdle, playOpening:
		return
	case playFailed:
		reason := p.failure().Error()
		d.stopPlayback()
		d.text(68, reason+" Choose More, then Other player, to try it elsewhere.")
		return
	}
	p.position, p.duration = int64(at*1e7), int64(length*1e7)
	if !p.started {
		p.started = true
		if getText(d.controls[66]) == "" {
			d.text(66, fmt.Sprintf("%.1f", length))
		}
		if d.clipPanel == 0 {
			d.text(68, playHint)
		}
		d.playerState()
	}
	if paused {
		d.text(62, "Play")
	} else {
		d.text(62, "Pause")
	}
	if !p.dragging {
		d.showPosition(p.position)
	}
	if p.mic {
		d.text(146, "Hearing: mic")
	} else {
		d.text(146, "Hearing: game")
	}
}

// The seek bar counts tenths of a second.
func (d *desk) showPosition(t int64) {
	w := d.controls[150]
	length, at := uintptr(d.playback.duration/1000000), uintptr(t/1000000)
	// Repaint only when the thumb moves.
	if send(w, 0x402, 0, 0) != length || send(w, 0x400, 0, 0) != at {
		send(w, 0x408, 0, length)
		send(w, 0x405, 1, at)
		win("InvalidateRect", w, 0, 0)
	}
	d.text(147, mediaLabel(t)+" / "+mediaLabel(d.playback.duration))
}

// Dragging only previews the time; the player seeks once on release.
func (d *desk) scrub(code int) {
	p := &d.playback
	if !p.ready() {
		return
	}
	t := int64(send(d.controls[150], 0x400, 0, 0)) * 1000000
	switch code {
	case 5: // TB_THUMBTRACK
		p.dragging = true
		d.text(147, mediaLabel(t)+" / "+mediaLabel(p.duration))
	case 8: // TB_ENDTRACK
		p.dragging = false
		p.skipTo(t)
	}
}
func (d *desk) playAction(id int) {
	p := &d.playback
	switch id {
	case 145:
		p.level(p.volume, !p.muted)
		d.text(145, "Mute")
		if p.muted {
			d.text(145, "Unmute")
		}
		return
	case 149:
		d.clipLarge = !d.clipLarge
		d.layoutClips()
		return
	}
	if id == 62 && !p.active() {
		name := d.selected(61, d.listings)
		path, err := panelClip(d.listDir, name)
		if err != nil {
			if name != "" {
				d.dialog(err.Error(), 48)
			}
			return
		}
		d.gallery.abort()
		d.text(68, "Opening clip…")
		var r rect
		win("GetClientRect", d.controls[140], uintptr(unsafe.Pointer(&r)))
		p.open(path, int(r.right), int(r.bottom))
		p.name = name
		return
	}
	if !p.ready() {
		return
	}
	switch id {
	case 62:
		_, paused, _, _ := p.status()
		p.pause(!paused)
	case 141:
		p.skipTo(p.position - 50000000)
	case 142:
		p.skipTo(p.position + 50000000)
	case 146:
		p.mic = !p.mic
		track := 0
		if p.mic {
			track = 1
		}
		p.useTrack(track)
	}
	d.pollPlayback()
}

// shortcut runs the player from the keyboard, except while typing or on a slider.
func (d *desk) shortcut(w, key uintptr) bool {
	if d.tab != 2 || !d.clipMain || d.busy || d.sheet != nil {
		return false
	}
	switch w {
	case d.controls[65], d.controls[66], d.controls[155], d.controls[150], d.controls[153], d.controls[154]:
		return false
	}
	id := 0
	switch key {
	case 0x20:
		if d.buttons[w] {
			return false // Space presses the focused button.
		}
		id = 62
	case 0x25:
		id = 141
	case 0x27:
		id = 142
	case 'F':
		id = 149
	case 'M':
		id = 145
	case 0x2e:
		id = 158
	default:
		return false
	}
	if (id == 141 || id == 142) && !d.playback.ready() {
		return false
	}
	d.action(id, 0)
	return true
}

func (d *desk) place(id, x, y, w, h int) {
	// Redraw instead of carrying old pixels along: the glass behind has changed.
	win("SetWindowPos", d.controls[id], 0, uintptr(d.px(x)), uintptr(d.px(y)), uintptr(d.px(w)), uintptr(d.px(h)), 0x114)
	win("InvalidateRect", d.controls[id], 0, 1)
}

// placePlayer moves the player between its small and large layout.
func (d *desk) placePlayer() {
	if d.clipLarge == d.placedLarge {
		return
	}
	d.placedLarge = d.clipLarge
	if d.clipLarge {
		d.place(140, 208, 88, 664, 374)
		d.place(150, 206, 470, 562, 28)
		d.place(147, 780, 472, 92, 24)
		for i, id := range []int{62, 141, 142, 145} {
			d.place(id, []int{208, 314, 378, 442}[i], 506, []int{100, 58, 58, 80}[i], 38)
		}
		d.place(153, 530, 512, 120, 28)
		d.place(149, 768, 506, 104, 38)
		d.place(68, 208, 554, 664, 24)
		d.text(149, "Shrink")
	} else {
		d.place(140, 492, 92, 376, 212)
		d.place(150, 490, 314, 288, 28)
		d.place(147, 786, 316, 84, 24)
		for i, id := range []int{62, 141, 142, 145} {
			d.place(id, []int{492, 586, 650, 714}[i], 348, []int{88, 58, 58, 72}[i], 38)
		}
		d.place(153, 792, 354, 78, 28)
		d.place(149, 780, 396, 88, 38)
		d.place(68, 492, 534, 376, 44)
		d.text(149, "Enlarge")
	}
	var r rect
	win("GetClientRect", d.controls[140], uintptr(unsafe.Pointer(&r)))
	d.playback.resize(int(r.right), int(r.bottom))
}
