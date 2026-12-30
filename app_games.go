package main

import "fmt"

const addTitle = "Add a game"

func (a *app) runningList(x, y, w float32) float32 {
	u, t := a.ui, a.ui.theme
	if len(a.apps) == 0 {
		b := box{x, y, w, 92}
		a.card(b)
		u.text("Looking for open games…", box{x + 16, y + 24, w - 32, 22}, a.st(semibold, 14.5, t.text), middle)
		u.text(fmt.Sprintf("Start one, or press Ctrl + Alt + F%d inside it.", a.state.Config.GameKey), box{x + 16, y + 47, w - 32, 20}, a.st(regular, 13, t.second), middle)
		return b.h
	}
	list := a.apps
	b := box{x, y, w, float32(len(list)) * 58}
	a.card(b)
	for i, path := range list {
		line := box{x, y + float32(i)*58, w, 58}
		if i > 0 {
			u.fill(box{x + 64, line.y, w - 80, 1}, 0, t.hair)
		}
		a.drawGame(path, box{x + 16, line.y + 12, 34, 34})
		u.text(gameLabel(path), box{x + 64, line.y + 10, w - 160, 20}, a.st(semibold, bodySize, t.text), startSide)
		u.text(path, box{x + 64, line.y + 30, w - 160, 18}, a.st(regular, 12, t.third), startSide)
		a.button("add/"+path, "Add", box{x + w - 78, line.y + 14, 62, 30}, buttonLook{kind: mainButton, small: true, name: " " + gameLabel(path)}, func() {
			if a.sync(panelRequest{Action: "add", Name: path}) {
				a.closeSheet()
				a.tell("check", gameLabel(path)+" added", false)
				a.turn++
			}
		})
	}
	return b.h
}
func (a *app) addGame() {
	a.apps = a.host.running(a.state.Games)
	a.present(&sheet{title: addTitle, text: "Open games and apps appear here as soon as they start.", cancel: "Close", wide: 500, tall: 296, body: func(b box) {
		a.scrolled("add", box{b.x - 6, b.y, b.w + 12, b.h}, func(top float32) float32 { return a.runningList(b.x, top+1, b.w) + 2 })
	}})
	a.scroll("add").goal = 0
}

func (a *app) gamesPage(view box) {
	if a.game != "" {
		a.gamePage(view)
		return
	}
	u, t := a.ui, a.ui.theme
	a.page_("Games", "Games", view, func(right, cy float32) {
		a.button("games/add", "Add Game", box{right - 124, cy - 17, 124, 34}, buttonLook{icon: "plus", small: true}, a.addGame)
	}, func(x, y, w float32) float32 {
		top := y
		if len(a.state.Games) == 0 {
			a.card(box{x, y, w, 170})
			u.icon("games", box{x, y + 30, w, 44}, 38, t.third)
			u.text("No games yet", box{x, y + 82, w, 24}, a.st(semibold, 16, t.text), middle)
			u.text("Add a game to start recording it.", box{x, y + 108, w, 20}, a.st(regular, 13.5, t.second), middle)
			return 170
		}
		const tall = 66
		a.card(box{x, y, w, tall * float32(len(a.state.Games))})
		for i, path := range a.state.Games {
			line := box{x, y, w, tall}
			y += tall
			id := "game/" + path
			hot := u.spring(id+"/hot", on(u.hot == id), 0.2)
			u.fill(line.inset(4, 4), 13, t.hover.fade(hot))
			if i > 0 {
				u.fill(box{x + 72, line.y, w - 88, 1}, 0, t.hair)
			}
			a.drawGame(path, box{x + 16, line.y + 13, 40, 40})
			note := "Uses your picture settings"
			if p, ok := a.state.Profiles[path]; ok {
				c, _ := p.apply(a.state.Config)
				note = fmt.Sprintf("Custom: %s, %d FPS, %d Mbps", optionName(0, c.Height), c.FPS, c.Mbps)
			}
			u.text(gameLabel(path), box{x + 72, line.y + 13, w - 130, 21}, a.st(semibold, 15, t.text), startSide)
			u.text(note, box{x + 72, line.y + 35, w - 130, 18}, a.st(regular, noteSize, t.second), startSide)
			u.icon("right", box{x + w - 34, line.y, 16, tall}, 13, t.third)
			open := func() { a.game = path; a.turn++; a.scroll("game").goal = 0 }
			u.add(region{id: id, at: line, focus: true, round: 14, name: gameLabel(path) + ", " + note, click: open, right: func() {
				a.popup("game", box{u.x, u.y, 10, 0}, []menuItem{{title: "Picture Settings", icon: "monitor", act: open}, {title: "Remove…", icon: "trash", danger: true, gap: true, act: func() { a.removeGame(path) }}}, false)
			}})
		}
		y += a.footnote(fmt.Sprintf("You can also press Ctrl + Alt + F%d inside a game to add or remove it.", a.state.Config.GameKey), x, y, w)
		return y - top
	})
}
func (a *app) removeGame(path string) {
	a.confirm("Remove "+gameLabel(path)+"?", "PlayItBack stops recording it and forgets its custom settings. Your saved clips stay.", "Remove", true, func() {
		if a.sync(panelRequest{Action: "remove", Name: path}) {
			a.game = ""
			a.turn++
		}
	})
}

// gamePage sets the picture for one game.
func (a *app) gamePage(view box) {
	u, t := a.ui, a.ui.theme
	path := a.game
	wide := min(view.w-48, 980)
	x := view.x + (view.w-wide)/2 - 4
	a.scrolled("game", view, func(top float32) float32 {
		y := top + 72
		a.drawGame(path, box{x + 4, y, 64, 64})
		u.text(gameLabel(path), box{x + 86, y + 7, wide - 90, 32}, a.st(display, 25, t.text), startSide)
		u.text(path, box{x + 86, y + 39, wide - 90, 18}, a.st(regular, noteSize, t.third), startSide)
		y += 92
		y += a.heading("Picture for this game", x, y, wide)
		var rows []row
		now := a.state.Profiles[path]
		global := a.state.Config
		values := nativeFields(&global)
		looks := []struct {
			name, icon string
			tint       ink
		}{{"Resolution", "monitor", 0x3f82f7ff}, {"Frame rate", "gauge", 0x2aa58aff}, {"Bitrate", "pulse", 0xe0793bff}, {"Encoder", "cpu", 0x8a63e8ff}, {"Video format", "film", 0x6d7380ff}, {"Picture shape", "aspect", 0x7a68eeff}, {"Capture", "record", 0x2f8fd8ff}}
		for i, f := range profileFields {
			standard := "Default (" + nativeOption(f, *values[f]) + ")"
			value := standard
			if now[i].Set {
				value = nativeOption(f, now[i].Value)
			}
			rows = append(rows, row{id: "profile/" + looks[i].name, icon: looks[i].icon, tint: looks[i].tint, title: looks[i].name, value: value, menu: func() []menuItem {
				items := []menuItem{{title: standard, checked: !now[i].Set, act: func() { a.profile(path, i, override{}) }}}
				for k, v := range nativeChoices(f) {
					items = append(items, menuItem{title: nativeOption(f, v), gap: k == 0, checked: now[i].Set && now[i].Value == v, act: func() { a.profile(path, i, override{true, v}) }})
				}
				return items
			}})
		}
		y += a.group(x, y, wide, rows)
		foot := "Default follows Settings. Anything you change here is used for this game only."
		if a.state.Profiles.effective(path, global).Grab == 1 {
			foot += " Whole screen also records anything shown on top of the game, such as notifications."
		}
		y += a.footnote(foot, x, y, wide)
		y += 24
		if now != (videoProfile{}) {
			a.button("game/reset", "Use Defaults", box{x, y, 136, 36}, buttonLook{}, func() { a.profile(path, -1, override{}) })
		}
		a.button("game/remove", "Remove Game", box{x + wide - 146, y, 146, 36}, buttonLook{tint: t.red}, func() { a.removeGame(path) })
		return y + 36 + 28 - top
	})
	k := min(max((a.scroll("game").at-20)/26, 0), 1)
	if k > 0 {
		u.frostBar(box{view.x, 0, view.w, barTall}, k)
		u.text(gameLabel(path), box{view.x, 0, view.w, barTall}, a.st(semibold, 15, t.text.fade(k)), middle)
	}
	a.button("game/back", "Games", box{x - 4, 14, 90, 32}, buttonLook{kind: bareButton, icon: "left", small: true}, func() { a.game = ""; a.turn++ })
}

func (a *app) profile(path string, field int, v override) {
	base := a.state.Profiles[path]
	next := base
	if field < 0 {
		next = videoProfile{}
	} else {
		next[field] = v
	}
	if next == base {
		return
	}
	run := func() {
		a.sync(panelRequest{Action: "profile", Name: path, Base: a.state.Config, ProfileBase: a.state.Profiles[path], ProfileNext: next})
	}
	if a.state.Seconds > 0 {
		a.confirm("Start a new replay?", "If a replay of "+gameLabel(path)+" is ready to save, this change clears it. Your saved clips stay.", "Change", false, run)
		return
	}
	run()
}
