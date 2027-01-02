package main

import "fmt"

var parts = []string{"Recording", "Sound", "Shortcuts", "General"}

// pick is a pop-up row for one numbered setting.
func (a *app) pick(field int, icon string, tint ink, title, note string) row {
	c := a.state.Config
	at := *nativeFields(&c)[field]
	return row{id: "set/" + title, icon: icon, tint: tint, title: title, note: note, value: nativeOption(field, at), menu: func() []menuItem {
		var items []menuItem
		for _, v := range nativeChoices(field) {
			items = append(items, menuItem{title: nativeOption(field, v), checked: v == at, act: func() {
				if field == 15 && v > 0 {
					a.host.sound(savedTone(v)) // Hear the choice.
				}
				a.change(func(c *settings) { *nativeFields(c)[field] = v })
			}})
		}
		return items
	}}
}
func (a *app) flip(icon string, tint ink, title, note string, value bool, edit func(*settings)) row {
	return row{id: "set/" + title, icon: icon, tint: tint, title: title, note: note, on: value, flip: func() { a.change(edit) }}
}
func not(v *int) { *v = 1 - *v }

func (a *app) settingsPage(view box) {
	a.page_("Settings", "Settings", view, func(right, cy float32) {
		a.segments("part/", box{right - 396, cy - 17, 396, 34}, parts, a.part, func(i int) { a.part = i; a.scroll("Settings").goal = 0 })
	}, func(x, y, w float32) float32 {
		top := y
		section := func(head string, rows []row, foot string) {
			if head != "" {
				y += a.heading(head, x, y, w)
			}
			y += a.group(x, y, w, rows)
			if foot != "" {
				y += a.footnote(foot, x, y, w)
			}
			y += 24
		}
		switch a.part {
		case 0:
			a.recordingPart(x, &y, w, section)
		case 1:
			a.soundPart(section)
		case 2:
			a.shortcutPart(section)
		default:
			a.generalPart(section)
		}
		return y - top - 24
	})
}

func (a *app) recordingPart(x float32, y *float32, w float32, section func(string, []row, string)) {
	u, t, c := a.ui, a.ui.theme, a.state.Config
	*y += a.heading("Quality", x, *y, w)
	gap := float32(12)
	each := (w - 2*gap) / 3
	for i, p := range qualityPresets {
		b := box{x + float32(i)*(each+gap), *y, each, 104}
		id := "preset/" + p.name
		picked := p.values == [3]int{c.Height, c.FPS, c.Mbps}
		k := u.spring(id+"/on", on(picked), 0.25)
		hot := u.spring(id+"/hot", on(u.hot == id), 0.2)
		a.card(b)
		u.fill(b, 16, t.hover.fade(hot*0.7))
		u.fill(b, 16, t.accent.fade(0.12*k))
		u.line(b, 16, 2, t.accent.fade(k))
		u.icon([]string{"leaf", "balance", "sparkle"}[i], box{b.x + 14, b.y + 14, 24, 24}, 22, mixInk(t.second, t.accentText, k))
		if picked {
			u.icon("check", box{b.x + b.w - 34, b.y + 14, 20, 20}, 16, t.accentText)
		}
		u.text(p.name, box{b.x + 16, b.y + 47, b.w - 24, 20}, a.st(semibold, 14.5, t.text), startSide)
		u.text(fmt.Sprintf("%dp, %d FPS, %d Mbps", p.values[0], p.values[1], p.values[2]), box{b.x + 16, b.y + 69, b.w - 24, 18}, a.st(regular, 12.5, t.second), startSide)
		state := ""
		if picked {
			state = ", selected"
		}
		u.add(region{id: id, at: b, focus: true, round: 16, name: p.name + ", quality" + state, click: func() {
			a.change(func(c *settings) { c.Height, c.FPS, c.Mbps = p.values[0], p.values[1], p.values[2] })
		}})
	}
	*y += 104 + 24
	shape := a.pick(16, "aspect", 0x7a68eeff, "Picture shape", "Automatic follows stretched screens, such as 4:3 in VALORANT")
	if a.state.Stretched && c.Shape == 0 {
		shape.note = "Your game's screen is stretched. Automatic makes clips match it"
	}
	section("", []row{{id: "set/check", icon: "record", tint: 0xd9483fff, title: "Recording check", note: "Records your game for a few seconds and tells you if everything works", button: "Check…", off: len(a.state.Games) == 0 || a.state.Paused, click: a.checkRecording}}, "")
	section("Benchmark", []row{
		{id: "set/lab", icon: "gauge", tint: 0x2fa36bff, title: "Test in your game", note: "Shows what recording costs in FPS and input lag. Takes 11 to 20 minutes", button: "Start…", off: len(a.state.Games) == 0, click: func() { a.benchmark("game") }},
		{id: "set/scene", icon: "monitor", tint: 0x5b7cfaff, title: "Test without a game", note: "Plays a test scene by itself. Best for comparing PCs", button: "Start…", click: func() { a.benchmark("scene") }},
		{id: "set/hook", icon: "sparkle", tint: 0x8a63e8ff, title: "Test a game hook", note: "An experiment in the test scene only. Takes about 11 minutes", button: "Start…", click: func() { a.benchmark("hook") }},
	}, "Every result says how sure it is.")
	grab := a.pick(17, "monitor", 0x2f8fd8ff, "Capture", "Whole screen can lower input lag in fullscreen games")
	foot := "Try Whole screen if a game feels slower while recording. You can also choose it for one game in Games. It records anything shown on top of the game, such as notifications."
	if c.Grab == 1 && a.state.Grab != "" {
		grab.note = a.state.Grab
	}
	section("Capture method", []row{grab}, foot)
	section("Replay", []row{
		a.pick(3, "timer", 0xe98a2eff, "Replay length", ""),
		a.pick(0, "monitor", 0x3f82f7ff, "Resolution", ""),
		a.pick(1, "gauge", 0x2aa58aff, "Frame rate", ""),
		a.pick(2, "pulse", 0xe0793bff, "Bitrate", ""),
		shape,
		a.flip("cursor", 0x6d7380ff, "Show the mouse pointer", "", c.Cursor == 1, func(c *settings) { not(&c.Cursor) }),
	}, fmt.Sprintf("A full replay is about %.0f MB and stays in memory until you save it.", float64(c.bytesPerSecond()*c.Seconds)/1e6))
	section("Advanced", []row{
		a.pick(6, "cpu", 0x8a63e8ff, "Encoder", ""),
		a.pick(7, "film", 0x6d7380ff, "Video format", ""),
		a.pick(10, "memory", 0x4f7df0ff, "Memory limit", ""),
		a.flip("sparkle", 0x26a477ff, "Adaptive frame rate", "Lowers recording FPS when this PC cannot keep up", c.Adaptive == 1, func(c *settings) { not(&c.Adaptive) }),
	}, "Automatic settings suit most PCs. With adaptive frame rate, 60 or 45 FPS drops to 30, and 30 to 24. Each switch can leave a brief gap. Your game's own settings never change.")
}

func (a *app) soundPart(section func(string, []row, string)) {
	c := a.state.Config
	source := a.pick(8, "wave", 0xe5528dff, "Record", "")
	source.off = c.AudioKbps == 0
	source.value = []string{"Everything you hear", "Game only (beta)"}[c.Source]
	menu := source.menu
	source.menu = func() []menuItem {
		items := menu()
		items[0].title, items[1].title = "Everything You Hear", "Game Only (Beta)"
		return items
	}
	mic := a.flip("mic", 0xe0793bff, "Microphone", "Saved as its own track, so you can mute it later", c.Mic == 1, func(c *settings) { not(&c.Mic) })
	mic.off = c.AudioKbps == 0
	section("In your clips", []row{source, a.pick(4, "sound", 0x3f82f7ff, "Sound quality", ""), mic}, a.soundFact())
	section("When you save", []row{a.pick(15, "note", 0x8a63e8ff, "Save sound", ""), a.pick(11, "bell", 0xd9483fff, "Notification", "")}, "")
}

func (a *app) shortcutPart(section func(string, []row, string)) {
	section("In a game", []row{
		a.pick(12, "save", 0x26a477ff, "Save replay", ""),
		a.pick(13, "games", 0x3f82f7ff, "Add or remove the game", ""),
	}, "Pick another key if a game already uses one of these.")
	fixed := func(title, key string) row { return row{title: title, value: key} }
	section("While watching a clip", []row{
		fixed("Play or pause", "Space"),
		fixed("Skip 5 seconds", "Left and Right"),
		fixed("Fill the window", "F"),
		fixed("Mute", "M"),
		fixed("Rename", "F2"),
		fixed("Delete", "Delete"),
	}, "")
}

func (a *app) generalPart(section func(string, []row, string)) {
	c, s := a.state.Config, a.state
	looks := []string{"Dark", "Light", "Match Windows"}
	look := row{id: "set/look", icon: "sparkle", tint: 0x7a68eeff, title: "Appearance", value: looks[c.Look], menu: func() []menuItem {
		var items []menuItem
		for i, name := range looks {
			items = append(items, menuItem{title: name, checked: i == c.Look, act: func() { a.change(func(c *settings) { c.Look = i }) }})
		}
		return items
	}}
	section("App", []row{
		look,
		{id: "set/startup", icon: "power", tint: 0x26a477ff, title: "Start with Windows", on: s.Startup, flip: func() { a.sync(panelRequest{Action: "startup"}) }},
		a.flip("battery", 0x2f9e4fff, "Battery saver", "Records at 30 FPS while on battery", c.BatterySaver, func(c *settings) { c.BatterySaver = !c.BatterySaver }),
	}, "")
	place := s.Folder
	folder := row{id: "set/folder", icon: "folder", tint: 0x3f82f7ff, title: "Clips folder", note: place, button: "Choose…", click: func() {
		if path := a.host.folder(place); path != "" {
			a.change(func(c *settings) { c.Folder = path })
		}
	}}
	rows := []row{folder}
	if c.Folder != "" {
		rows = append(rows, row{id: "set/videos", icon: "back", tint: 0x6d7380ff, title: "Use the Videos folder again", button: "Reset", click: func() { a.change(func(c *settings) { c.Folder = "" }) }})
	}
	rows = append(rows, row{id: "set/limit", icon: "drive", tint: 0xe0793bff, title: "Automatic cleanup", value: limitName(c.StorageGB), menu: func() []menuItem {
		var items []menuItem
		for _, n := range storageLimits {
			items = append(items, menuItem{title: limitName(n), checked: n == c.StorageGB, act: func() { a.limit(n) }})
		}
		return items
	}})
	section("Storage", rows, "Cleanup runs after a save and permanently deletes the oldest clips above the limit. Favorites always stay.")
	section("About", []row{
		a.updateRow(),
		a.flip("bell", 0xd9483fff, "Check for updates daily", "Only tells you. Nothing downloads by itself", c.Updates, func(c *settings) { c.Updates = !c.Updates }),
		{id: "set/log", icon: "log", tint: 0x6d7380ff, title: "Recording log", note: "Shows why recording stopped, if it ever does", button: "Show", click: func() { a.host.show(logPath) }},
		{id: "set/report", icon: "info", tint: 0x6d7380ff, title: "Diagnostics report", note: "Has no clips, game names or paths. Nothing is uploaded", button: "Export", click: func() {
			if a.sync(panelRequest{Action: "diagnostics"}) {
				a.host.show(join(home, "Replay150-diagnostics.json"))
			}
		}},
	}, "")
}
func limitName(gb int) string {
	if gb == 0 {
		return "Off"
	}
	return fmt.Sprintf("Above %d GB", gb)
}
func (a *app) limit(n int) {
	set := func() { a.change(func(c *settings) { c.StorageGB = n }) }
	if n == 0 || n == a.state.Config.StorageGB {
		set()
		return
	}
	a.confirm(fmt.Sprintf("Keep at most %d GB of clips?", n), "After your next save, PlayItBack can permanently delete older clips it made, including test clips. Favorites stay. Move anything else you want to keep to another folder first.", "Turn On", true, set)
}
