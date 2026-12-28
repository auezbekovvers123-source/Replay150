package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

// MFPlay is loaded only in the Studio process, on the UI's COM apartment.
// Vtable slots include IUnknown. The Windows x64 PROPVARIANT uses an 8-byte header.
const (
	mfPlay          = 3
	mfPause         = 4
	mfSetPosition   = 7
	mfGetPosition   = 8
	mfDuration      = 9
	mfState         = 13
	mfCreateItem    = 14
	mfSetItem       = 16
	mfSetVolume     = 20
	mfSetMute       = 24
	mfUpdate        = 32
	mfShutdown      = 38
	itemHasVideo    = 10
	itemStreamCount = 14
	itemSelect      = 16
)

type mediaTime struct {
	kind  uint64
	ticks int64
	extra uint64
}

var timeFormat syscall.GUID // MFP_POSITIONTYPE_100NS = GUID_NULL
var createPlayer = syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "mfplay.dll")).NewProc("MFPCreateMediaPlayer")

type playback struct {
	player                     uintptr
	opening                    time.Time
	position, duration, resume int64
	volume                     int
	muted, mic, dual, playing  bool
	dragging                   bool
	name                       string
}

func (p *playback) close() {
	if p.player != 0 {
		com(p.player, mfShutdown)
		com(p.player, 2)
	}
	*p = playback{volume: p.volume, muted: p.muted}
}
func (p *playback) open(hwnd uintptr, path string, mic bool, resume int64) (ok bool) {
	p.close()
	if createPlayer.Find() != nil {
		return false
	}
	var player uintptr
	hr, _, _ := createPlayer.Call(0, 0, 0, 0, hwnd, uintptr(unsafe.Pointer(&player)))
	if int32(hr) < 0 || player == 0 {
		return false
	}
	p.player = player
	defer func() {
		if !ok {
			p.close()
		}
	}()
	var item uintptr
	if int32(com(player, mfCreateItem, uintptr(unsafe.Pointer(wide(path))), 1, 0, uintptr(unsafe.Pointer(&item)))) < 0 || item == 0 {
		return false
	}
	defer com(item, 2)
	var count, video, selected uint32
	if int32(com(item, itemHasVideo, uintptr(unsafe.Pointer(&video)), uintptr(unsafe.Pointer(&selected)))) < 0 || video == 0 || selected == 0 {
		return false
	}
	// Replay150 muxes video first, followed by playback and optional mic.
	p.dual = int32(com(item, itemStreamCount, uintptr(unsafe.Pointer(&count)))) >= 0 && count == 3
	if mic && !p.dual {
		return false
	}
	if p.dual {
		track := uintptr(1)
		if mic {
			track = 2
		}
		if int32(com(item, itemSelect, 3-track, 0)) < 0 || int32(com(item, itemSelect, track, 1)) < 0 {
			return false
		}
		if int32(com(item, itemHasVideo, uintptr(unsafe.Pointer(&video)), uintptr(unsafe.Pointer(&selected)))) < 0 || selected == 0 {
			return false
		}
	}
	if int32(com(player, mfSetItem, item)) < 0 {
		return false
	}
	p.mic, p.resume, p.opening = mic, resume, time.Now()
	return true
}
func (p *playback) clock(method int) int64 {
	var v mediaTime
	if int32(com(p.player, method, uintptr(unsafe.Pointer(&timeFormat)), uintptr(unsafe.Pointer(&v)))) < 0 || (v.kind&0xffff != 20 && v.kind&0xffff != 21) {
		return 0
	}
	return v.ticks
}
func (p *playback) seek(t int64) {
	if t < 0 {
		t = 0
	}
	if t > p.duration {
		t = p.duration
	}
	v := mediaTime{kind: 20, ticks: t}
	com(p.player, mfSetPosition, uintptr(unsafe.Pointer(&timeFormat)), uintptr(unsafe.Pointer(&v)))
}
func (p *playback) sound() {
	if p.player == 0 {
		return
	}
	com(p.player, mfSetVolume, uintptr(math.Float32bits(float32(p.volume)/100)))
	var mute uintptr
	if p.muted {
		mute = 1
	}
	com(p.player, mfSetMute, mute)
}
func mediaLabel(t int64) string { s := t / 10000000; return fmt.Sprintf("%d:%02d", s/60, s%60) }

// Player controls work only while a clip is open.
func (d *desk) playerState() {
	p := &d.playback
	open := p.player != 0 && p.opening.IsZero()
	d.enable(open, 141, 142, 150, 151, 152)
	d.enable(open, 146)
	if track := d.clipMain && open && p.dual; track != d.clipTrack {
		d.clipTrack = track
		d.reveal(2)
	}
}
func (d *desk) stopPlayback() {
	d.playback.close()
	send(d.controls[150], 0x405, 1, 0)
	d.playerState()
	d.text(62, "Play")
	d.text(146, "Audio")
	d.text(147, "")
	win("InvalidateRect", d.controls[140], 0, 1)
}
func (d *desk) playbackFailed() {
	d.stopPlayback()
	d.text(68, "This clip cannot play here. Choose More, then Other player, or install the Windows codec it needs.")
}
func (d *desk) pollPlayback() {
	p := &d.playback
	if p.player == 0 {
		return
	}
	var state uint32
	if int32(com(p.player, mfState, uintptr(unsafe.Pointer(&state)))) < 0 {
		d.playbackFailed()
		return
	}
	if !p.opening.IsZero() {
		if time.Since(p.opening) > 8*time.Second {
			d.playbackFailed()
			return
		}
		p.duration = p.clock(mfDuration)
		if state == 0 || p.duration <= 0 {
			return
		}
		p.opening = time.Time{}
		if getText(d.controls[66]) == "" {
			d.text(66, fmt.Sprintf("%.1f", float64(p.duration)/1e7))
		}
		p.sound()
		if p.resume > 0 {
			p.seek(p.resume)
		}
		if int32(com(p.player, mfPlay)) < 0 {
			d.playbackFailed()
			return
		}
		return
	}
	p.playing = state == 2
	if p.playing {
		d.text(62, "Pause")
	} else {
		d.text(62, "Play")
	}
	p.position = p.clock(mfGetPosition)
	d.playerState()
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
	// Repaint only when the thumb moves, or the bar flickers four times a second.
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
	if p.player == 0 || !p.opening.IsZero() {
		return
	}
	t := int64(send(d.controls[150], 0x400, 0, 0)) * 1000000
	switch code {
	case 5: // TB_THUMBTRACK
		p.dragging = true
		d.text(147, mediaLabel(t)+" / "+mediaLabel(p.duration))
	case 8: // TB_ENDTRACK
		p.dragging = false
		p.seek(t)
		p.position = t
	}
}
func (d *desk) playAction(id int) {
	p := &d.playback
	if id == 62 && p.player == 0 || id == 146 && p.dual {
		path, err := panelClip(d.listDir, d.selected(61, d.listings))
		if err != nil {
			d.dialog(err.Error(), 48)
			return
		}
		d.gallery.abort()
		d.text(68, "Opening clip…")
		if !p.open(d.controls[140], path, id == 146 && !p.mic, p.position) {
			d.playbackFailed()
			return
		}
		p.name = d.selected(61, d.listings)
		d.playerState()
		d.text(68, "")
		return
	}
	if id == 145 {
		p.muted = !p.muted
		p.sound()
		d.text(145, "Mute")
		if p.muted {
			d.text(145, "Unmute")
		}
		return
	}
	if p.player == 0 || !p.opening.IsZero() {
		return
	}
	switch id {
	case 62:
		if p.playing {
			com(p.player, mfPause)
		} else {
			if p.position >= p.duration-1000000 {
				p.seek(0)
			}
			com(p.player, mfPlay)
		}
	case 141:
		p.seek(p.position - 50000000)
	case 142:
		p.seek(p.position + 50000000)
	case 146:
		d.text(68, "This clip has no separate microphone track.")
	}
}
