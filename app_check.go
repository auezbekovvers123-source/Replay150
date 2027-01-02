package main

import (
	"fmt"
	"strings"
	"time"
)

// Two sheets that follow work in the recorder: the recording check and updates.

const checkTitle, updateTitle = "Recording check", "Software update"

// follow opens a sheet when the recorder has news, and keeps an open one fresh.
func (a *app) follow() {
	free := a.sheet == nil || !a.sheet.open
	if r := a.state.Check; r != nil && free && (r.Stage == "done" || r.Stage == "failed") && !a.player.large {
		a.showCheck()
		free = false
	}
	up := a.state.Update
	if up.Asked && free {
		a.showUpdate()
		a.sync(panelRequest{Action: "updateSeen"})
		return
	}
	if up.Stage == "checking" || up.Stage == "downloading" {
		a.poll(250 * time.Millisecond)
	}
}

// poll asks again sooner than the usual second.
func (a *app) poll(d time.Duration) {
	if a.polling {
		return
	}
	a.polling = true
	a.host.after(d, func() {
		a.polling = false
		a.sync(panelRequest{})
	})
}

// benchmark explains what happens before the app closes for it.
func (a *app) benchmark(kind string) {
	s := &sheet{title: "Benchmark in your game", wide: 460, ok: "Start", cancel: "Cancel",
		text: "PlayItBack closes and clears the current replay. Windows asks for permission to read frame times.\n\nThen open your game fullscreen and keep doing the same thing, such as walking around a practice range. A sound tells you when it starts and when it is done, 11 to 20 minutes later. Then the result opens.\n\nPress Ctrl+Alt+End to stop.",
		yes:  func() { a.sync(panelRequest{Action: "benchmark", Name: kind}) }}
	if kind == "scene" {
		s.title = "Benchmark without a game"
		s.text = "PlayItBack closes and clears the current replay. Windows asks for permission to read frame times.\n\nThen a test scene fills your screen for 11 to 20 minutes. Leave the PC alone until the result opens.\n\nPress Ctrl+Alt+End to stop."
	}
	if kind == "hook" {
		s.title = "Test a game hook"
		s.text = "PlayItBack closes and clears the current replay. Windows asks for permission to read frame times.\n\nA test scene then fills your screen for about 11 minutes and copies its own picture, as a hook inside a game would. Your games are not touched. Leave the PC alone until the result opens.\n\nPress Ctrl+Alt+End to stop."
	}
	a.present(s)
}

func (a *app) checkRecording() {
	if a.state.Check != nil {
		a.showCheck()
		return
	}
	n := min(testSeconds, a.state.Config.Seconds)
	a.present(&sheet{title: "Check your recording", wide: 440, ok: "Start", cancel: "Cancel",
		text: fmt.Sprintf("After you choose Start, open your game and play for %d seconds. You hear a sound when it is done, and the result appears here. Your replay stays ready.", n),
		yes: func() {
			if a.sync(panelRequest{Action: "test"}) {
				a.showCheck()
			}
		}})
}

func (a *app) showCheck() {
	s := &sheet{title: checkTitle, wide: 480}
	seen := func() { a.sync(panelRequest{Action: "cancelTest"}) }
	fix := ""
	s.yes = func() {
		clip := ""
		if r := a.state.Check; r != nil {
			clip = r.Clip
		}
		seen()
		if fix != "" {
			a.repair(fix)
		} else if clip != "" {
			a.readClips()
			a.watch(clip)
		}
	}
	s.live = func(s *sheet) {
		r := a.state.Check
		if r == nil {
			s.gone = nil
			a.closeSheet()
			return
		}
		s.text, s.ok, s.cancel, s.gone, fix = "", "", "Hide", nil, ""
		s.tall = 76
		switch r.Stage {
		case "waiting":
			s.title, s.cancel, s.gone = "Now open your game", "Cancel Check", seen
		case "recording":
			s.title, s.cancel, s.gone = "Recording your game", "Cancel Check", seen
		case "reading":
			s.title = "Looking at the clip"
		default:
			s.title, s.cancel, s.gone = r.headline(), "Done", seen
			for _, l := range r.Lines {
				if fix == "" && l.Fix != "" {
					fix = l.Fix
				}
			}
			if fix != "" {
				s.ok = repairs[fix].label
			} else if r.Clip != "" {
				s.ok = "Watch Clip"
			}
			s.tall = 0
			for _, l := range r.Lines {
				s.tall += a.findingTall(l, s.wide-48)
			}
		}
	}
	s.body = func(b box) {
		if r := a.state.Check; r != nil {
			a.checkBody(r, b)
		}
	}
	a.present(s)
}

func (a *app) findingTall(l checkLine, w float32) float32 {
	if l.Text == "" {
		return 34
	}
	return 34 + 18*float32(len(a.ui.type_.wrap(l.Text, a.st(regular, 13, 0), w-38)))
}
func (a *app) checkBody(r *checkReport, b box) {
	u, t := a.ui, a.ui.theme
	if len(r.Lines) == 0 {
		line, part := "Waiting for a game you added. Switch to it now.", float32(0)
		if r.Stage == "recording" {
			line = fmt.Sprintf("Keep playing. %d of %d seconds.", r.Done, r.Of)
			part = float32(r.Done) / float32(max(r.Of, 1))
		} else if r.Stage == "reading" {
			line, part = "Checking picture and sound. This takes a few seconds.", 1
		}
		a.progress("check/part", box{b.x, b.y + 10, b.w, 8}, part)
		u.text(line, box{b.x, b.y + 32, b.w, 20}, a.st(regular, 13.5, t.second), startSide)
		return
	}
	y := b.y
	for _, l := range r.Lines {
		h := a.findingTall(l, b.w)
		icon, c := []string{"check", "info", "warning"}[l.Level], []ink{t.accentText, t.yellow, t.red}[l.Level]
		u.fill(box{b.x, y + 1, 26, 26}, 13, c.fade(0.18))
		u.icon(icon, box{b.x, y + 1, 26, 26}, 15, c)
		u.text(l.Title, box{b.x + 38, y + 3, b.w - 38, 20}, a.st(semibold, bodySize, t.text), startSide)
		u.paragraph(l.Text, b.x+38, y+23, b.w-38, a.st(regular, 13, t.second), startSide)
		y += h
	}
}
func (a *app) progress(id string, b box, part float32) {
	u, t := a.ui, a.ui.theme
	k := u.spring(id, min(max(part, 0), 1), 0.4)
	u.fill(b, b.h/2, t.track)
	if k > 0.005 {
		u.fill(box{b.x, b.y, max(b.w*k, b.h), b.h}, b.h/2, t.accent)
	}
}

// repairs are the settings that a recording check can suggest.
var repairs = map[string]struct {
	label string
	edit  func(*settings)
}{
	"shape":   {"Match My Screen", func(c *settings) { c.Shape = autoShape }},
	"encoder": {"Use Automatic Encoder", func(c *settings) { c.Encoder = automatic }},
	"source":  {"Record All Sound", func(c *settings) { c.Source = 0 }},
	"lighter": {"Use Performance", func(c *settings) {
		c.Height, c.FPS, c.Mbps = qualityPresets[0].values[0], qualityPresets[0].values[1], qualityPresets[0].values[2]
	}},
}

func (a *app) repair(fix string) {
	before := a.state.Config
	a.change(repairs[fix].edit)
	if a.state.Config != before {
		a.tell("check", "Changed. Run the check again to be sure", false)
	}
}

// Updates.

func (s updateState) percent() string {
	if s.Total <= 0 {
		return sizeName(s.Done)
	}
	return fmt.Sprintf("%d%%", min(s.Done*100/s.Total, 100))
}
func (a *app) updateRow() row {
	up := a.state.Update
	r := row{id: "set/update", icon: "download", tint: 0x3f82f7ff, title: "PlayItBack " + currentVersion, note: "Settings and clips stay when you update", button: "Check for Updates", click: func() { a.sync(panelRequest{Action: "update"}) }}
	switch up.Stage {
	case "checking":
		r.button, r.off = "Checking…", true
	case "available", "downloading", "ready":
		r.note, r.button, r.main, r.click = "Version "+strings.TrimPrefix(up.Tag, "v")+" is available", "Update…", true, a.showUpdate
	}
	return r
}
func (a *app) showUpdate() {
	a.present(&sheet{title: updateTitle, wide: 460, stay: true,
		yes: func() {
			switch a.state.Update.Stage {
			case "available":
				a.sync(panelRequest{Action: "download"})
			case "ready":
				a.sync(panelRequest{Action: "install", Name: a.where()})
			case "failed":
				a.sync(panelRequest{Action: "update"})
				a.sync(panelRequest{Action: "updateSeen"})
			default:
				a.closeSheet()
			}
		},
		live: func(s *sheet) {
			up := a.state.Update
			name := "PlayItBack " + strings.TrimPrefix(up.Tag, "v")
			s.text, s.ok, s.cancel, s.tall, s.gone = "", "", "Close", 40, nil
			switch up.Stage {
			case "checking":
				s.title = "Checking for updates"
			case "available":
				s.title, s.ok, s.cancel = name+" is available", "Download", "Later"
				s.text, s.tall = "You have "+strings.TrimPrefix(currentVersion, "v")+". You can keep playing while it downloads.", 0
				for _, n := range up.Notes {
					s.tall += a.noteTall(n, s.wide-48)
				}
			case "downloading":
				s.title, s.cancel, s.tall = "Downloading "+name, "Hide", 58
			case "ready":
				s.title, s.ok, s.cancel, s.tall = name+" is ready", "Restart and Update", "Later", 0
				s.text = "PlayItBack closes for a few seconds and opens here again. Settings and clips stay."
				if a.state.Seconds > 0 {
					s.text += fmt.Sprintf(" The %s that is ready to save is cleared, so save it first if you want it.", clock(a.state.Seconds))
				}
			case "installing":
				s.title, s.text, s.tall = "Updating", "PlayItBack opens again in a moment.", 0
			case "failed":
				s.title, s.text, s.ok, s.tall = "The update did not work", up.Problem, "Try Again", 0
			default:
				s.title, s.ok, s.cancel, s.tall = "PlayItBack is up to date", "OK", "", 0
				s.text = "You have the newest version, " + strings.TrimPrefix(currentVersion, "v") + "."
			}
		},
		body: func(b box) {
			u, t, up := a.ui, a.ui.theme, a.state.Update
			switch up.Stage {
			case "checking":
				u.text("Asking GitHub…", b, a.st(regular, 13.5, t.second), startSide)
			case "available":
				for _, n := range up.Notes {
					u.fill(box{b.x + 3, b.y + 7, 5, 5}, 2.5, t.accentText)
					u.paragraph(n, b.x+18, b.y, b.w-18, a.st(regular, 13.5, t.text), startSide)
					b.y += a.noteTall(n, b.w)
				}
			case "downloading":
				part := float32(0)
				line := sizeName(up.Done)
				if up.Total > 0 {
					part = float32(up.Done) / float32(up.Total)
					line += " of " + sizeName(up.Total)
				}
				a.progress("update/part", box{b.x, b.y + 6, b.w, 8}, part)
				st := a.st(regular, 13.5, t.second)
				st.even = true
				u.text(line, box{b.x, b.y + 26, b.w, 20}, st, startSide)
				a.button("update/stop", "Stop", box{b.x + b.w - 62, b.y + 22, 62, 28}, buttonLook{small: true}, func() { a.sync(panelRequest{Action: "stopDownload"}) })
			}
		}})
}
func (a *app) noteTall(s string, w float32) float32 {
	return 6 + 19*float32(len(a.ui.type_.wrap(s, a.st(regular, 13.5, 0), w-18)))
}

// where names the open page, so Studio can return to it after an update.
func (a *app) where() string { return fmt.Sprintf("%d %d", a.page, a.part) }
func (a *app) resume(place string) {
	page, part := 0, 0
	if n, _ := fmt.Sscanf(place, "%d %d", &page, &part); n != 2 || page < 0 || page >= len(places) || part < 0 || part >= len(parts) {
		return
	}
	a.page, a.part = page, part
	a.tell("check", "Updated to "+strings.TrimPrefix(currentVersion, "v"), false)
}
