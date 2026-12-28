package main

import (
	"context"
	"fmt"
	"os"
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

const trimHint = "Play the clip, then choose Set start and Set end. Cuts land close to those points."

// Trim and More share one space, so at most one is open.
func (d *desk) layoutClips() {
	d.clipList = d.clipMain && !d.clipLarge
	d.clipTrim = d.clipList && d.clipPanel == 159
	d.clipMore = d.clipList && d.clipPanel == 165
	d.clipTrack = d.clipMain && d.playback.ready() && d.playback.dual()
	d.drawScene()
	d.placePlayer()
	d.reveal(2)
	if d.clipLarge && win("GetFocus") == d.controls[12] {
		win("SetFocus", d.controls[62])
	}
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
	if !p.ready() {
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
			if !d.playback.active() {
				win("InvalidateRect", d.controls[140], 0, 1)
			}
			win("InvalidateRect", d.controls[45], 0, 0)
		default:
			return
		}
	}
	if d.tab != 2 && d.tab != 0 || d.busy || win("IsIconic", d.w) != 0 {
		return
	}
	w := d.controls[61]
	top := int(send(w, 0x18e, 0, 0))
	indices := [9]int{int(send(w, 0x188, 0, 0)), top, top + 1, top + 2, top + 3, top + 4, top + 5, top + 6, top + 7}
	names := []string{}
	if d.tab == 0 && d.latest != "" {
		names = append(names, d.latest)
	}
	for _, i := range indices {
		if d.tab == 2 && i >= 0 && i < len(d.listings) {
			names = append(names, d.listings[i])
		}
	}
	for i, name := range names {
		key, seen := g.keys[name]
		if !seen {
			var err error
			key, err = thumbKey(d.current.Folder, name)
			if err != nil {
				g.keys[name] = thumbnailKey{}
				continue
			}
			g.keys[name] = key
			win("InvalidateRect", w, 0, 1)
			if i == 0 {
				win("InvalidateRect", d.controls[45], 0, 0)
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
	if item.id == 45 {
		name = d.latest
	} else if item.id == 61 {
		if int(item.action) >= len(d.listings) {
			return
		}
		name = d.listings[item.action]
		d.rowBack(item)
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
			title = "♥ " + title
			color = mint
		}
		when := name[:16]
		if t, err := time.Parse("2006-01-02 15-04", when); err == nil {
			when = t.Format("2 Jan 15:04")
		}
		if info.Seconds > 0 {
			when += fmt.Sprintf(" · %d:%02d", info.Seconds/60, info.Seconds%60)
		}
		label := rect{r.left + int32(d.px(98)), r.top + int32(d.px(9)), r.right - int32(d.px(8)), r.bottom}
		d.write(dc, label, title, color, d.bold, 0x8820)
		label.top += int32(d.px(21))
		d.write(dc, label, when, mutedColor, d.normal, 0x8820)
		r.left += int32(d.px(8))
		r.top += int32(d.px(8))
		r.right = r.left + int32(d.px(80))
		r.bottom = r.top + int32(d.px(44))
	} else if d.playback.look(func(pix []byte, w, h int) { d.stretch(dc, r, pix, w, h) }) {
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
	d.stretch(dc, r, pixels, thumbWidth, thumbHeight)
}

// stretch draws a top-down BGRA picture into r.
func (d *desk) stretch(dc uintptr, r rect, pix []byte, w, h int) {
	if w <= 0 || h <= 0 || len(pix) < w*h*4 {
		return
	}
	mode := uintptr(4) // HALFTONE
	if int(r.right-r.left) == w && int(r.bottom-r.top) == h {
		mode = 3 // Same size: a plain copy.
	}
	paint("SetStretchBltMode", dc, mode)
	header := [10]int32{40, int32(w), int32(-h), 32<<16 | 1, 0, int32(w * h * 4)}
	paint("StretchDIBits", dc, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), 0, 0, uintptr(w), uintptr(h), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&header[0])), 0, 0xcc0020)
}

// findLatest picks the newest clip for Home. File names sort by time.
func (d *desk) findLatest() {
	if d.gallery.keys == nil || d.listDir != d.current.Folder {
		d.gallery.keys = map[string]thumbnailKey{}
	}
	d.latest = ""
	files, _ := os.ReadDir(d.current.Folder)
	for i := len(files) - 1; i >= 0 && d.latest == ""; i-- {
		if files[i].Type().IsRegular() && clipName.MatchString(files[i].Name()) {
			d.latest = files[i].Name()
		}
	}
	d.hasLatest = d.latest != ""
	if d.hasLatest {
		d.details = d.call(panelRequest{Action: "clips"}).Clips
		info := clipDetails(d.details, d.latest)
		title := info.Title
		if title == "" {
			title = info.Game
		}
		if title == "" {
			title = "Latest clip"
		}
		d.text(47, title)
	}
	win("InvalidateRect", d.controls[45], 0, 0)
	if d.tab == 0 {
		d.reveal(0)
	}
}

// watchLatest opens Clips and plays the newest one.
func (d *desk) watchLatest() {
	name := d.latest
	d.filter = allClips
	d.show(2)
	for i, n := range d.listings {
		if n == name {
			send(d.controls[61], 0x186, uintptr(i), 0)
			d.selectClip()
			d.playAction(62)
		}
	}
}
