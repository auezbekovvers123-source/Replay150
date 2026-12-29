package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

type clip struct {
	name string
	clipInfo
	at time.Time
}

func (c clip) label() string {
	s := c.Title
	if s == "" {
		s = c.Game
	}
	if s == "" {
		s = "Replay"
	}
	if c.Title == "" && strings.Contains(c.name, " test") {
		s += " test"
	}
	if strings.Contains(c.name, "-trim-") {
		s += " (trimmed)"
	}
	return s
}
func day(t, now time.Time) string {
	d := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) }
	switch int(d(now).Sub(d(t)).Hours() / 24) {
	case 0:
		return "Today"
	case 1:
		return "Yesterday"
	}
	if t.Year() == now.Year() {
		return t.Format("2 January")
	}
	return t.Format("2 January 2006")
}

// period is the heading a clip appears under. Older clips share one, so the grid stays full.
func period(t, now time.Time) string {
	d := day(t, now)
	switch {
	case d == "Today" || d == "Yesterday" || t.After(now):
		return d
	case day(t.AddDate(0, 0, 7), now) == "Today" || t.AddDate(0, 0, 7).After(now):
		return "Previous 7 Days"
	case t.Year() == now.Year():
		return t.Format("January")
	}
	return t.Format("January 2006")
}
func (c clip) when() string {
	s := day(c.at, time.Now()) + ", " + c.at.Format("15:04")
	if c.Seconds > 0 {
		s += "  ·  " + clock(c.Seconds)
	}
	return s
}

type clipsState struct {
	all, shown []clip
	filter     string
	keys       map[string]thumbnailKey
	cache      thumbCache
	want       []string
	cancel     context.CancelFunc
	done       chan bool
	problem    bool
}

// readClips lists the folder. File names sort by time.
func (a *app) readClips() {
	if a.busy {
		return
	}
	c := &a.clips
	details := a.host.call(panelRequest{Action: "clips"}).Clips
	files, err := os.ReadDir(a.state.Folder)
	c.problem = err != nil && !os.IsNotExist(err) || err != nil && a.state.Config.Folder != ""
	c.keys = map[string]thumbnailKey{}
	c.all = nil
	for i := len(files) - 1; i >= 0; i-- {
		name := files[i].Name()
		if !files[i].Type().IsRegular() || !clipName.MatchString(name) {
			continue
		}
		at, _ := time.ParseInLocation("2006-01-02 15-04-05", name[:19], time.Local)
		c.all = append(c.all, clip{name, clipDetails(details, name), at})
	}
	a.filterClips()
}
func (a *app) filterClips() {
	c := &a.clips
	c.shown = nil
	for _, v := range c.all {
		if clipMatches(v.clipInfo, c.filter) {
			c.shown = append(c.shown, v)
		}
	}
	if len(c.shown) == 0 && c.filter != "" && c.filter != favoriteClips {
		c.filter = "" // The last clip of that game is gone.
		c.shown = c.all
	}
}
func (a *app) clip(name string) clip {
	for _, c := range a.clips.all {
		if c.name == name {
			return c
		}
	}
	return clip{name: name}
}

func (a *app) thumb(name string) (*picture, bool) {
	c := &a.clips
	key, seen := c.keys[name]
	if !seen {
		key, _ = thumbKey(a.state.Folder, name)
		c.keys[name] = key
	}
	if key.path == "" {
		return nil, true
	}
	p, ok := c.cache.look(key)
	if !ok && len(c.want) < 60 {
		c.want = append(c.want, name)
	}
	return p, ok
}

// feedThumbs decodes one preview at a time, for what is on screen.
func (a *app) feedThumbs() {
	c := &a.clips
	want := c.want
	c.want = nil
	if c.done != nil || a.busy {
		return
	}
	for _, name := range want {
		key := c.keys[name]
		if _, ok := c.cache.get(key); ok || key.path == "" {
			continue
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan bool)
		c.cancel, c.done = cancel, done
		go func() {
			t := decodeThumb(ctx, key, a.host.command)
			stopped := ctx.Err() != nil
			cancel()
			close(done)
			a.host.post(func() {
				if c.done == done {
					c.done = nil
				}
				if !stopped {
					c.cache.add(t)
				}
			})
		}()
		return
	}
}

// abort stops a running preview and waits, so its file can be moved.
func (c *clipsState) abort() {
	if c.done != nil {
		c.cancel()
		<-c.done
		c.done = nil
	}
}

func (a *app) clipPicture(c clip, b box, r float32) {
	u := a.ui
	u.fill(b, r, 0x0b0c0eff)
	p, done := a.thumb(c.name)
	if p != nil {
		k := u.enter("thumb/"+c.name, 0, 1, 0.3)
		u.moved(0, 0, k, func() { a.cover(p, b, r) })
	} else if done {
		u.icon("film", b, 28, 0xffffff60)
	}
}

// cover fills b with a 16:9 picture and hides what does not fit.
func (a *app) cover(p *picture, b box, r float32) {
	u := a.ui
	want := b.w / b.h
	have := float32(p.w) / float32(p.h)
	if want/have > 0.985 && want/have < 1.015 {
		u.image(p, b, r, 0, true)
		return
	}
	key := scaleKey{p, -int(u.snap(b.w)), -int(u.snap(b.h))}
	c := u.scales[key]
	if c == nil {
		w, h := p.w, p.h
		if want > have {
			h = int(float32(p.w) / want)
		} else {
			w = int(float32(p.h) * want)
		}
		x, y := (p.w-w)/2, (p.h-h)/2
		c = newPicture(w, h)
		for row := 0; row < h; row++ {
			copy(c.pix[row*w*4:(row+1)*w*4], p.pix[((y+row)*p.w+x)*4:])
		}
		u.scales[key] = c
	}
	u.image(c, b, r, 0, true)
}

func (a *app) clipsPage(view box) {
	u, t, c := a.ui, a.ui.theme, &a.clips
	a.page_("Clips", "Clips", view, func(right, cy float32) {
		if len(c.all) == 0 {
			return
		}
		name := c.filter
		if name == "" {
			name = allClips
		}
		st := a.st(semibold, 13, 0)
		w := min(u.type_.width(name, st)+62, 240)
		b := box{right - w, cy - 17, w, 34}
		a.button("clips/filter", name, b, buttonLook{small: true, icon: "down", after: true, name: ", filter"}, func() { a.popup("filter", b, a.filters(), true) })
		a.button("clips/folder", "", box{b.x - 44, b.y, 34, 34}, buttonLook{small: true, icon: "folder", name: "Open clips folder"}, func() { a.host.open(a.state.Folder) })
	}, func(x, y, w float32) float32 {
		top := y
		if len(c.shown) == 0 {
			head, line := "No clips yet", fmt.Sprintf("Press Alt + F%d while you play. Your replays appear here.", a.state.Config.SaveKey)
			if c.problem {
				head, line = "Clips folder unavailable", "Reconnect the drive, or choose another folder in Settings."
			} else if c.filter == favoriteClips {
				head, line = "No favorites yet", "Open a clip and choose the heart to keep it here."
			}
			u.icon("clips", box{x, view.h/2 - 90, w, 60}, 50, t.third)
			u.text(head, box{x, view.h/2 - 20, w, 30}, a.st(display, 22, t.text), middle)
			u.text(line, box{x, view.h/2 + 12, w, 22}, a.st(regular, bodySize, t.second), middle)
			return view.h - 110
		}
		const gap = 18
		cols := max(int((w+gap)/(226+gap)), 2)
		each := (w - gap*float32(cols-1)) / float32(cols)
		tall := each*9/16 + 54
		last, col := "", 0
		now := time.Now()
		for _, v := range c.shown {
			if d := period(v.at, now); d != last {
				if col > 0 {
					y += tall + 10
				}
				if last != "" {
					y += 14
				}
				u.text(d, box{x + 2, y, w, 24}, a.st(semibold, 16, t.text), startSide)
				y += 34
				last, col = d, 0
			} else if col == cols {
				y += tall + 10
				col = 0
			}
			a.clipCard(v, box{x + float32(col)*(each+gap), y, each, tall}, view)
			col++
		}
		return y + tall - top
	})
}
func (a *app) clipCard(c clip, b box, view box) {
	u, t := a.ui, a.ui.theme
	id := "clip/" + c.name
	pic := box{b.x, b.y, b.w, b.h - 54}
	open := func() { a.watch(c.name) }
	r := region{id: id, at: b.inset(0, 0), focus: true, round: 14, click: open, right: func() {
		a.popup("clip", box{u.x, u.y, 10, 0}, append([]menuItem{{title: "Play", icon: "play", act: open}}, a.clipMenu(c)...), false)
	}}
	if b.y > view.h+60 || b.y+b.h < -60 { // Out of sight, but the keyboard can still reach it.
		r.name = c.label()
		u.add(r)
		return
	}
	r.name = c.label() + ", " + c.when()
	hot := u.spring(id+"/hot", on(u.hot == id), 0.22)
	u.shadow(pic, 14, 10+12*hot, 3+3*hot, t.shadow.fade(0.5+0.5*hot))
	u.moved(0, -2*hot, 1, func() {
		a.clipPicture(c, pic, 14)
		u.rim(pic, 14, 1, 0xffffff2a, 0xffffff0c)
		if hot > 0.02 {
			p := box{pic.x + pic.w/2 - 23, pic.y + pic.h/2 - 23, 46, 46}
			u.moved(0, 0, hot, func() {
				u.fill(p, 23, 0x000000a0)
				u.icon("play", box{p.x + 1, p.y, p.w, p.h}, 20, 0xffffffff)
			})
		}
		if c.Seconds > 0 {
			st := a.st(semibold, 11.5, 0xffffffff)
			w := u.type_.width(clock(c.Seconds), st) + 14
			tag := box{pic.x + pic.w - w - 8, pic.y + pic.h - 28, w, 20}
			u.fill(tag, 7, 0x000000a8)
			u.text(clock(c.Seconds), tag, st, middle)
		}
		if c.Favorite {
			u.fill(box{pic.x + 8, pic.y + pic.h - 30, 23, 23}, 11.5, 0x000000a8)
			u.icon("heart", box{pic.x + 8, pic.y + pic.h - 30, 23, 23}, 13, 0xff6b81ff)
		}
	})
	u.text(c.label(), box{b.x + 3, pic.y + pic.h + 9, b.w - 6, 20}, a.st(semibold, 13.5, t.text), startSide)
	sub := c.at.Format("15:04")
	if d := day(c.at, time.Now()); d != "Today" && d != "Yesterday" {
		sub = d + ", " + sub
	}
	if c.Title != "" && c.Game != "" {
		sub = c.Game + "  ·  " + sub
	}
	u.text(sub, box{b.x + 3, pic.y + pic.h + 29, b.w - 6, 18}, a.st(regular, 12.5, t.second), startSide)
	u.add(r)
}
func (a *app) filters() []menuItem {
	c := &a.clips
	games := map[string]bool{}
	for _, v := range c.all {
		if v.Game != "" {
			games[v.Game] = true
		}
	}
	names := []string{}
	for g := range games {
		names = append(names, g)
	}
	sort.Strings(names)
	var items []menuItem
	for i, n := range append([]string{allClips, favoriteClips}, names...) {
		set := n
		if i == 0 {
			set = ""
		}
		items = append(items, menuItem{title: n, checked: set == c.filter, gap: i == 2, act: func() {
			c.filter = set
			a.filterClips()
			a.turn++
			a.scroll("Clips").goal = 0
		}})
	}
	return items
}

// clipMenu is shared by the clip list and the player.
func (a *app) clipMenu(c clip) []menuItem {
	love := "Add to Favorites"
	if c.Favorite {
		love = "Remove from Favorites"
	}
	return []menuItem{
		{title: love, icon: "heart", act: func() { a.favorite(c) }},
		{title: "Rename…", icon: "pencil", hint: "F2", act: func() { a.rename(c) }},
		{title: "Show in Folder", icon: "folder", gap: true, act: func() {
			if path, err := panelClip(a.state.Folder, c.name); err != nil {
				a.alert(err.Error())
			} else {
				a.host.show(path)
			}
		}},
		{title: "Open in Another Player", icon: "out", act: func() {
			if path, err := panelClip(a.state.Folder, c.name); err != nil {
				a.alert(err.Error())
			} else if !a.host.open(path) {
				a.alert("Windows could not open this clip.")
			}
		}},
		{title: "Delete…", icon: "trash", danger: true, gap: true, hint: "Del", act: func() { a.remove(c) }},
	}
}
func (a *app) saveInfo(c clip) bool {
	if a.busy {
		return false
	}
	r := a.host.call(panelRequest{Action: "clip", Name: c.name, Clip: c.clipInfo})
	if r.Error != "" {
		a.alert(r.Error)
		return false
	}
	a.readClips()
	return true
}
func (a *app) favorite(c clip) {
	c.Favorite = !c.Favorite
	if a.saveInfo(c) {
		if c.Favorite {
			a.tell("heart", "Added to Favorites. Cleanup keeps it", false)
		} else {
			a.tell("heartline", "Removed from Favorites", false)
		}
	}
}
func (a *app) rename(c clip) {
	f := &a.title
	*f = field{text: []rune(c.Title), limit: 80}
	f.at = len(f.text)
	save := func() {
		c.Title = cleanTitle(string(f.text))
		a.saveInfo(c)
	}
	a.present(&sheet{title: "Rename clip", text: "The file name stays the same.", ok: "Save", cancel: "Cancel", tall: 40, yes: save, body: func(b box) {
		a.textField("sheet/title", "Title", c.label(), b, f)
	}})
	f.enter = a.accept
	a.ui.focusFirst = "sheet/title"
}
func (a *app) remove(c clip) {
	a.confirm("Delete “"+c.label()+"”?", "The clip from "+strings.ToLower(day(c.at, time.Now())[:1])+day(c.at, time.Now())[1:]+" at "+c.at.Format("15:04")+" moves to the Recycle Bin.", "Delete", true, func() {
		path, err := panelClip(a.state.Folder, c.name)
		if err != nil {
			a.alert(err.Error())
			a.readClips()
			return
		}
		if a.player.name == c.name {
			a.leavePlayer()
			a.turn++
		}
		a.clips.abort() // Both let go of the file first.
		if err := a.host.recycle(path); err != nil {
			a.tell("warning", err.Error(), true)
		} else {
			a.tell("trash", "Moved to the Recycle Bin", false)
		}
		a.readClips()
	})
}
