package main

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type gallery struct {
	cache     thumbCache
	keys      map[string]thumbnailKey
	cancel    context.CancelFunc
	done      chan thumbnail
	discarded bool
}

func (d *desk) galleryControls() {
	d.playback.volume = 80
	d.section(2, &d.clipEmpty, func() {
		d.label(2, 167, "", 218, 110, 620, 28, d.bold)
		d.label(2, 168, "", 218, 144, 620, 50, 0)
		d.button(2, 166, "Open folder", 218, 206, 186)
	})
	d.section(2, &d.clipMain, func() {
		d.label(2, 60, "", 218, 80, 256, 26, 0)
		d.add(2, 154, "COMBOBOX", "", 0x210003, 638, 28, 200, 290, d.normal)
		// Fixed-height owner drawn rows retain standard keyboard navigation.
		d.add(2, 61, "LISTBOX", "", 0xa10151, 218, 110, 256, 412, 0)
		send(d.controls[61], 0x1a0, 0, uintptr(d.px(58)))
		d.add(2, 140, "STATIC", "", 0xd, 486, 110, 352, 198, 0)
		d.add(2, 150, "msctls_trackbar32", "", 0x10010, 482, 314, 268, 28, 0)
		send(d.controls[150], 0x417, 0, 50)  // Arrow keys move 5 s.
		send(d.controls[150], 0x415, 0, 100) // Page keys move 10 s.
		d.label(2, 147, "", 756, 318, 84, 24, 0)
		d.button(2, 62, "Play", 486, 346, 72)
		d.button(2, 141, "−5 s", 562, 346, 50)
		d.button(2, 142, "+5 s", 616, 346, 50)
		d.button(2, 145, "Mute", 670, 346, 74)
		d.add(2, 153, "msctls_trackbar32", "", 0x10010, 748, 351, 92, 28, 0)
		send(d.controls[153], 0x417, 0, 10)
		send(d.controls[153], 0x415, 0, 20)
		send(d.controls[153], 0x405, 1, 80)
		d.button(2, 157, "Favorite", 486, 395, 112)
		d.button(2, 159, "Trim", 606, 395, 112)
		d.button(2, 165, "More", 726, 395, 112)
		d.label(2, 68, "", 218, 536, 620, 42, 0)
	})
	// Only clips with a separate microphone track need this choice.
	d.section(2, &d.clipTrack, func() { d.button(2, 146, "Audio", 678, 72, 160) })
	d.section(2, &d.clipTrim, func() {
		d.button(2, 151, "Set start", 486, 444, 100)
		d.edit(2, 65, "0", 592, 448, 66)
		d.button(2, 152, "Set end", 666, 444, 100)
		d.edit(2, 66, "", 772, 448, 66)
		d.button(2, 67, "Save trimmed copy", 486, 487, 352)
	})
	d.section(2, &d.clipMore, func() {
		d.edit(2, 155, "", 486, 448, 262)
		send(d.controls[155], 0xc5, 80, 0)
		d.button(2, 156, "Rename", 754, 444, 84)
		d.button(2, 148, "Other player", 486, 487, 136)
		d.button(2, 64, "Open folder", 628, 487, 118)
		d.button(2, 158, "Delete", 752, 487, 86)
	})
}

const trimHint = "Play the clip, then choose Set start and Set end. Cuts land close to those points."

// Trim and More share one space, so at most one is open.
func (d *desk) layoutClips() {
	d.clipTrim = d.clipMain && d.clipPanel == 159
	d.clipMore = d.clipMain && d.clipPanel == 165
	d.clipTrack = d.clipMain && d.playback.player != 0 && d.playback.opening.IsZero() && d.playback.dual
	d.reveal(2)
	win("InvalidateRect", d.controls[159], 0, 1)
	win("InvalidateRect", d.controls[165], 0, 1)
}

// Rebuild the filter from games present in this folder, keeping the choice.
func (d *desk) showFilters(games map[string]bool) {
	next := []string{allClips, favoriteClips}
	if d.filter != "" && d.filter != allClips && d.filter != favoriteClips {
		games[d.filter] = true
	}
	var names []string
	for name := range games {
		names = append(names, name)
	}
	sort.Strings(names)
	next = append(next, names...)
	w := d.controls[154]
	if strings.Join(next, "\n") != strings.Join(d.filters, "\n") {
		d.filters = next
		send(w, 0x14b, 0, 0)
		for _, name := range next {
			user.NewProc("SendMessageW").Call(w, 0x143, 0, uintptr(unsafe.Pointer(wide(name))))
		}
	}
	for i, name := range next {
		if name == d.filter || i == 0 {
			send(w, 0x14e, uintptr(i), 0)
		}
	}
}
func (d *desk) showDetails() {
	name := d.selected(61, d.listings)
	info := clipDetails(d.details, name)
	d.text(155, info.Title)
	d.text(157, "Favorite")
	if info.Favorite {
		d.text(157, "Unfavorite")
	}
	d.enable(name != "", 155, 156, 157, 158, 159, 62, 65, 66, 67, 148)
	d.playerState()
}
func (d *desk) editClip(toggle bool) {
	name := d.selected(61, d.listings)
	info := clipDetails(d.details, name)
	if toggle {
		info.Favorite = !info.Favorite
	} else {
		info.Title = getText(d.controls[155])
	}
	r := d.call(panelRequest{Action: "clip", Name: name, Clip: info})
	if r.Error != "" {
		d.dialog(r.Error, 48)
		return
	}
	d.library()
	switch {
	case !toggle:
		d.text(68, "Title saved. The file name stays the same.")
	case info.Favorite:
		d.text(68, "Favorite saved. Automatic cleanup keeps this clip.")
	default:
		d.text(68, "Removed from favorites. Automatic cleanup can delete this clip if it is managed.")
	}
}

type fileOperation struct {
	window   uintptr
	action   uint32
	from, to uintptr
	flags    uint16
	aborted  int32
	maps     uintptr
	title    uintptr
}

func (d *desk) deleteClip() {
	name := d.selected(61, d.listings)
	path, err := panelClip(d.listDir, name)
	if err != nil {
		d.dialog(err.Error(), 48)
		return
	}
	label := name
	if title := clipDetails(d.details, name).Title; title != "" {
		label = title + "\n" + name
	}
	if !d.dialog("Move this clip to the Recycle Bin?\n\n"+label, 0x124) {
		return
	}
	// The confirmation pumps messages, so act only on the clip it named.
	if d.selected(61, d.listings) == name {
		d.stopPlayback()
	}
	d.gallery.abort()
	if g := &d.gallery; g.done != nil {
		select {
		case t := <-g.done: // The decoder has exited and released the file.
			g.done <- t
		case <-time.After(time.Second):
		}
	}
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return
	}
	from = append(from, 0)
	// Silent, undoable, but Windows still warns before a permanent delete.
	op := fileOperation{window: d.w, action: 3, from: uintptr(unsafe.Pointer(&from[0])), flags: 0x4454}
	code, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW").Call(uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(from)
	d.library()
	if code != 0 || op.aborted != 0 {
		d.text(68, "The clip was not deleted. Close other apps using it and try again.")
	} else {
		d.text(68, "Moved to the Recycle Bin.")
	}
}
func (d *desk) markTrim(id int) {
	p := &d.playback
	if p.player == 0 || !p.opening.IsZero() {
		d.text(68, "Play the clip and pause at the right moment first, or type the time in seconds.")
		return
	}
	d.text(65+id-151, fmt.Sprintf("%.1f", float64(p.position)/1e7))
}
func (g *gallery) abort() {
	if g.cancel != nil {
		g.cancel()
		g.discarded = true
	}
}
func (d *desk) selectClip() {
	d.stopPlayback()
	d.gallery.abort()
	d.text(65, "0")
	d.text(66, "")
	d.text(68, "")
	if d.clipPanel == 159 {
		d.text(68, trimHint)
	}
	d.showDetails()
	d.nextThumbnail()
}
func (d *desk) nextThumbnail() {
	g := &d.gallery
	if g.done != nil {
		select {
		case t := <-g.done:
			g.cancel()
			if !g.discarded {
				g.cache.add(t)
			}
			g.done = nil
			g.cancel = nil
			win("InvalidateRect", d.controls[61], 0, 1)
			if d.playback.player == 0 {
				win("InvalidateRect", d.controls[140], 0, 1)
			}
		default:
			return
		}
	}
	if d.tab != 2 || d.playback.player != 0 || d.busy || win("IsIconic", d.w) != 0 {
		return
	}
	w := d.controls[61]
	top := int(send(w, 0x18e, 0, 0))
	indices := [9]int{int(send(w, 0x188, 0, 0)), top, top + 1, top + 2, top + 3, top + 4, top + 5, top + 6, top + 7}
	for _, i := range indices {
		if i < 0 || i >= len(d.listings) {
			continue
		}
		name := d.listings[i]
		key, seen := g.keys[name]
		if !seen {
			var err error
			key, err = thumbKey(d.listDir, name)
			if err != nil {
				g.keys[name] = thumbnailKey{}
				continue
			}
			g.keys[name] = key
			win("InvalidateRect", w, 0, 1)
			if i == indices[0] {
				win("InvalidateRect", d.controls[140], 0, 1)
			}
		}
		if key.path == "" {
			continue
		}
		if _, ok := g.cache.get(key); ok {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan thumbnail, 1)
		g.cancel, g.done, g.discarded = cancel, done, false
		go func() {
			done <- decodeThumb(ctx, key, func(ctx context.Context, args ...string) *exec.Cmd {
				c := exec.CommandContext(ctx, engine, args...)
				c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x4000}
				return c
			})
		}()
		return
	}
}
func (d *desk) drawClip(item *drawItem) {
	r, dc := item.bounds, item.dc
	name := d.selected(61, d.listings)
	if item.id == 61 {
		if int(item.action) >= len(d.listings) {
			return
		}
		name = d.listings[item.action]
		bg := uintptr(paper)
		if item.itemState&1 != 0 {
			bg = 0x493c2e
		}
		fillArea(dc, r, bg)
		if item.itemState&16 != 0 {
			user.NewProc("DrawFocusRect").Call(dc, uintptr(unsafe.Pointer(&r)))
		}
		info := clipDetails(d.details, name)
		title := info.Title
		if title == "" {
			title = info.Game
		}
		if title == "" {
			title = "Replay"
		}
		if strings.Contains(name, " test") {
			title = "Test · " + title
		}
		if strings.Contains(name, "-trim-") {
			title = "Trim · " + title
		}
		color := uintptr(textColor)
		if info.Favorite {
			title = "★ " + title
			color = mint
		}
		when := name[:16]
		if t, err := time.Parse("2006-01-02 15-04", when); err == nil {
			when = t.Format("2 Jan 15:04")
		}
		if info.Seconds > 0 {
			when += fmt.Sprintf(" · %d:%02d", info.Seconds/60, info.Seconds%60)
		}
		label := rect{r.left + int32(d.px(95)), r.top + int32(d.px(8)), r.right - int32(d.px(4)), r.bottom}
		d.write(dc, label, title, color, d.bold, 0x8820)
		label.top += int32(d.px(21))
		d.write(dc, label, when, mutedColor, d.normal, 0x8820)
		r.left += int32(d.px(5))
		r.top += int32(d.px(6))
		r.right = r.left + int32(d.px(80))
		r.bottom = r.top + int32(d.px(45))
	} else if d.playback.player != 0 {
		com(d.playback.player, mfUpdate)
		return
	}
	fillArea(dc, r, 0x100e0c)
	key, seen := d.gallery.keys[name]
	pixels, ok := d.gallery.cache.get(key)
	if len(pixels) != thumbBytes {
		// Cached failures and unreadable files say so; pending ones stay blank.
		if ok || seen && key.path == "" {
			d.write(dc, r, "No preview", mutedColor, d.normal, 0x825)
		}
		return
	}
	paint("SetStretchBltMode", dc, 4) // HALFTONE
	// Top-down, uncompressed BGRA DIB.
	header := [10]int32{40, thumbWidth, -thumbHeight, 32<<16 | 1, 0, thumbBytes}
	gdi.NewProc("StretchDIBits").Call(dc, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0, 0, thumbWidth, thumbHeight, uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header[0])), 0, 0xcc0020)
}
