package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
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
	d.label(2, 60, "", 218, 78, 623, 27, 0)
	// Fixed-height owner drawn rows retain standard keyboard navigation.
	d.add(2, 61, "LISTBOX", "", 0xa10151, 218, 110, 256, 298, 0)
	send(d.controls[61], 0x1a0, 0, 58)
	d.add(2, 140, "STATIC", "", 0xd, 486, 110, 352, 198, 0)
	d.button(2, 62, "Play", 486, 316, 84)
	d.button(2, 141, "−5 s", 576, 316, 56)
	d.button(2, 142, "+5 s", 638, 316, 56)
	d.label(2, 147, "", 706, 325, 135, 26, 0)
	d.button(2, 143, "−", 486, 361, 47)
	d.button(2, 144, "+", 539, 361, 47)
	d.button(2, 145, "Mute 80%", 592, 361, 108)
	d.button(2, 146, "Audio", 706, 361, 132)
	d.button(2, 63, "Refresh", 218, 413, 113)
	d.button(2, 64, "Folder", 338, 413, 136)
	d.button(2, 148, "Open externally", 486, 413, 207)
	d.button(2, 149, "Stop", 700, 413, 138)
	d.edit(2, 65, "0", 218, 469, 82)
	d.edit(2, 66, "", 308, 469, 82)
	d.label(2, 0, "Start / end in seconds", 402, 472, 186, 27, 0)
	d.button(2, 67, "Save trimmed copy", 595, 465, 243)
	d.label(2, 68, "", 218, 517, 620, 54, 0)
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
	d.text(68, "Select a replay to preview. Trims snap to nearby keyframes.")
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
	indices := [7]int{int(send(w, 0x188, 0, 0)), top, top + 1, top + 2, top + 3, top + 4, top + 5}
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
		title := strings.ReplaceAll(name[11:19], "-", ":")
		if strings.Contains(name, " test") {
			title += " · Test"
		}
		if strings.Contains(name, "-trim-") {
			title += " · Trim"
		}
		label := rect{r.left + 95, r.top + 7, r.right, r.bottom}
		old := paint("SelectObject", dc, d.normal)
		paint("SetTextColor", dc, textColor)
		paint("SetBkMode", dc, 1)
		user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(fmt.Sprintf("%s\n%s", title, name[:10])))), ^uintptr(0), uintptr(unsafe.Pointer(&label)), 0x800)
		paint("SelectObject", dc, old)
		r.left += 5
		r.top += 6
		r.right = r.left + 80
		r.bottom = r.top + 45
	} else if d.playback.player != 0 {
		com(d.playback.player, mfUpdate)
		return
	}
	fillArea(dc, r, 0x100e0c)
	pixels, ok := d.gallery.cache.get(d.gallery.keys[name])
	if !ok || len(pixels) != thumbBytes {
		return
	}
	// Top-down, uncompressed BGRA DIB.
	header := [10]int32{40, thumbWidth, -thumbHeight, 32<<16 | 1, 0, thumbBytes}
	gdi.NewProc("StretchDIBits").Call(dc, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0, 0, thumbWidth, thumbHeight, uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header[0])), 0, 0xcc0020)
}
