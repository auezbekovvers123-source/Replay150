package main

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
)

// sharing is the copy for Discord that is being made.
type sharing struct {
	stop context.CancelFunc
	part float32
}

const shareTitle = "Making a copy for Discord"

var shareDir = filepath.Join(home, "Share")

// share puts a small enough copy of the clip on the clipboard as a file.
func (a *app) share(c clip, start, end float64) {
	if a.sharing != nil {
		return
	}
	path, err := panelClip(a.state.Folder, c.name)
	if err != nil {
		a.alert(err.Error())
		return
	}
	if p := &a.player; p.name != "" {
		if _, paused, _, _ := p.status(); !paused {
			a.playPause()
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	job := &sharing{stop: stop}
	a.sharing = job
	// A short clip is ready at once, so the sheet waits a moment.
	a.host.after(350*time.Millisecond, func() {
		if a.sharing == job && a.sheet == nil {
			a.present(&sheet{title: shareTitle, cancel: "Cancel", wide: 420, tall: 48, gone: stop, body: func(b box) {
				a.progress("share/part", box{b.x, b.y + 6, b.w, 8}, job.part)
				a.ui.text(fmt.Sprintf("%d%%. Your clip stays as it is.", int(job.part*100)), box{b.x, b.y + 24, b.w, 20}, a.st(regular, 13.5, a.ui.theme.second), startSide)
			}})
		}
	})
	name := shareName(c.label())
	go func() {
		out, err := shareClip(ctx, path, shareDir, name, start, end, a.host.command, func(part float32) {
			a.host.post(func() { job.part = part })
		})
		a.host.post(func() {
			stopped := ctx.Err() != nil
			stop()
			a.sharing = nil
			if s := a.sheet; s != nil && s.open && s.title == shareTitle {
				s.gone = nil
				a.closeSheet()
			}
			switch {
			case stopped:
			case err != nil:
				a.alert(err.Error())
			case !a.host.copyFile(out):
				a.alert("Windows did not accept the copy. Another program is using the clipboard. Try again.")
			default:
				a.tell("check", "Copied. Press Ctrl+V in Discord", false)
			}
		})
	}()
}

// copyOriginal copies the clip itself, for people with Nitro or other apps.
func (a *app) copyOriginal(c clip) {
	if path, err := panelClip(a.state.Folder, c.name); err != nil {
		a.alert(err.Error())
	} else if !a.host.copyFile(path) {
		a.alert("Windows did not accept the copy. Another program is using the clipboard. Try again.")
	} else {
		a.tell("check", "Original file copied", false)
	}
}
