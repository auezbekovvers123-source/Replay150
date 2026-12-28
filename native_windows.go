package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var gdi = syscall.NewLazyDLL("gdi32.dll")

// Looking a function up by name costs more than most calls, so keep the result.
var procs sync.Map

func proc(dll *syscall.LazyDLL, name string) *syscall.LazyProc {
	if p, ok := procs.Load(name); ok {
		return p.(*syscall.LazyProc)
	}
	p := dll.NewProc(name)
	procs.Store(name, p)
	return p
}

// Many Windows calls run our window code before they return, and that can move
// Go's stack. The directive keeps variables passed by address on the heap, so
// Windows never writes to where one used to be.
//
//go:uintptrescapes
func win(name string, a ...uintptr) uintptr { v, _, _ := proc(user, name).Call(a...); return v }

//go:uintptrescapes
func paint(name string, a ...uintptr) uintptr { v, _, _ := proc(gdi, name).Call(a...); return v }

//go:uintptrescapes
func send(w, msg, a, b uintptr) uintptr { return win("SendMessageW", w, msg, a, b) }
func setText(w uintptr, s string) {
	user.NewProc("SetWindowTextW").Call(w, uintptr(unsafe.Pointer(wide(s))))
}
func getText(w uintptr) string {
	var a [2048]uint16
	user.NewProc("GetWindowTextW").Call(w, uintptr(unsafe.Pointer(&a[0])), 2048)
	return syscall.UTF16ToString(a[:])
}

type rect struct{ left, top, right, bottom int32 }
type winClass struct {
	size, style                                      uint32
	proc                                             uintptr
	classExtra, winExtra                             int32
	instance, icon, cursor, brush, menu, name, small uintptr
}
type drawItem struct {
	kind, id, action, state, itemState uint32
	window, dc                         uintptr
	bounds                             rect
	data                               uintptr
}
type desk struct {
	dpi           int
	gallery       gallery
	playback      playback
	profileBase   videoProfile
	profileGlobal settings

	wellBrush                                uintptr
	back                                     *picture // Light behind the glass.
	page                                     scene
	sceneKey                                 string
	sheet                                    *sheet
	part                                     int     // Open section in Settings.
	parts                                    [4]bool // The same, as visibility flags.
	settingBar                               bool
	profileName                              string
	profileDirty                             bool
	hot                                      uintptr          // Button under the pointer.
	muted                                    map[uintptr]bool // Supporting text.
	buttons                                  map[uintptr]bool
	meter                                    [2]int // Buffered and total seconds last drawn on the ruler.
	w, instance, normal, bold, heading, hero uintptr
	tabs                                     [7][]uintptr
	nav                                      int // Highlighted page. The game picker has no button of its own.
	running                                  []string
	canCancel                                bool
	clipMain, clipEmpty, clipTrim, clipMore  bool // Visible Clips sections, derived in layoutClips.
	clipTrack                                bool
	clipList, clipLarge, placedLarge         bool // The player can cover the clip list.
	motion                                   motion
	latest                                   string // Newest clip, shown on Home.
	hasLatest                                bool
	clipPanel                                int // 0, 159 for trim or 165 for more.
	tab                                      int
	controls                                 map[int]uintptr
	config                                   settings
	current                                  panelState
	listings, games                          []string
	details                                  map[string]clipInfo
	filter                                   string
	filters                                  []string
	optional                                 map[uintptr]*bool // Controls shown only while their section is open.
	expanded                                 bool
	listDir                                  string
	dirty, loading, busy                     bool
	in                                       *json.Decoder
	out                                      *json.Encoder
	trimDone                                 chan panelState
	lastCPU                                  uint64
	lastTime                                 time.Time
	lastPID                                  int
}

var windowUI *desk

func (d *desk) brand() uintptr { return typeface(d.px(22), 600) }
func typeface(height, weight int) uintptr {
	v, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Segoe UI"))))
	return v
}

// px converts a 96 DPI layout measurement to the system display scale.
func (d *desk) px(n int) int { return (n*d.dpi + 48) / 96 }

func (d *desk) add(tab, id int, class, title string, style uintptr, x, y, w, h int, f uintptr) uintptr {
	if class == "COMBOBOX" {
		style |= 0x210 // Owner-drawn rows that keep their strings.
	}
	v, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(title))), 0x40000000|style, uintptr(d.px(x)), uintptr(d.px(y)), uintptr(d.px(w)), uintptr(d.px(h)), d.w, uintptr(id), d.instance, 0)
	if v == 0 {
		panic(err)
	}
	if f == 0 {
		f = d.normal
	}
	send(v, 0x30, f, 0)
	if tab < 0 {
		win("ShowWindow", v, 5)
	} else {
		d.tabs[tab] = append(d.tabs[tab], v)
	}
	if id != 0 {
		d.controls[id] = v
	}
	if class == "COMBOBOX" {
		send(v, 0x153, ^uintptr(0), uintptr(d.px(28)))
		send(v, 0x153, 0, uintptr(d.px(30)))
		darkCombo(v)
	}
	if class == "LISTBOX" {
		darkScroll(v)
	}
	return v
}
func (d *desk) label(t, id int, s string, x, y, w, h int, f uintptr) {
	d.add(t, id, "STATIC", s, 0x80, x, y, w, h, f)
}

// caption is supporting text: field names, hints and explanations.
func (d *desk) caption(t, id int, s string, x, y, w, h int) {
	d.muted[d.add(t, id, "STATIC", s, 0x80, x, y, w, h, 0)] = true
}
func (d *desk) button(t, id int, s string, x, y, w int) {
	d.buttons[d.add(t, id, "BUTTON", s, 0x1000b, x, y, w, 38, d.bold)] = true
}
func (d *desk) edit(t, id int, s string, x, y, w int) {
	v := d.add(t, id, "EDIT", s, 0x10080, x, y, w, 24, 0)
	send(v, 0xc5, 1024, 0)
}
func (d *desk) text(id int, s string) {
	if w := d.controls[id]; getText(w) != s {
		setText(w, s)
		if d.buttons[w] {
			win("InvalidateRect", w, 0, 0)
		}
	}
}
func (d *desk) enable(on bool, ids ...int) {
	for _, id := range ids {
		w, v := d.controls[id], uintptr(0)
		if on {
			v = 1
		} else if win("GetFocus") == w {
			win("SetFocus", d.controls[10+d.nav]) // Never strand keyboard focus.
		}
		if win("IsWindowEnabled", w) != v {
			win("EnableWindow", w, v)
			win("InvalidateRect", w, 0, 0)
		}
	}
}
func (d *desk) call(q panelRequest) panelState {
	var r panelState
	if d.out.Encode(q) != nil || d.in.Decode(&r) != nil {
		os.Exit(0)
	}
	return r
}

// reveal applies the current page and section flags to one page's controls.
func (d *desk) reveal(tab int) {
	focus := win("GetFocus")
	for _, w := range d.tabs[tab] {
		mode := uintptr(0)
		if open := d.optional[w]; tab == d.tab && (open == nil || *open) {
			mode = 5
		} else if w == focus {
			win("SetFocus", d.controls[10+d.nav])
		}
		win("ShowWindow", w, mode)
	}
}
func (d *desk) show(n int) {
	if d.tab == 0 && n != 0 {
		win("KillTimer", d.w, 2)
	}
	if d.tab == 2 && n != 2 {
		d.gallery.abort()
		d.stopPlayback()
		win("KillTimer", d.w, 2)
	}
	d.nav = n
	if n == pickPage {
		d.nav = 3
	}
	if n == 0 && len(d.current.Games) == 0 {
		n = pickPage // Nothing on Overview works before the first game.
	}
	d.canCancel = d.nav == 3
	d.tab = n
	for i := range d.parts {
		d.parts[i] = i == d.part
	}
	d.settingBar = d.part < 3
	if n == 0 {
		win("SetTimer", d.w, 2, 240, 0)
		d.findLatest()
	}
	if n == 2 {
		win("SetTimer", d.w, 2, 100, 0)
		d.library()
	}
	d.drawScene()
	for i := range d.tabs {
		d.reveal(i)
	}
	for i, p := range pages { // As many Settings sections as pages.
		win("InvalidateRect", d.controls[10+p.page], 0, 0)
		win("InvalidateRect", d.controls[180+i], 0, 0)
	}
	if n == pickPage {
		d.running = nil
		d.showRunning()
	}
	if n == 3 && !d.profileDirty {
		d.gameList()
	}
	d.refresh()
}

// section ties every control the callback adds on one page to a visibility flag.
func (d *desk) section(tab int, open *bool, build func()) {
	n := len(d.tabs[tab])
	build()
	for _, w := range d.tabs[tab][n:] {
		if d.optional[w] == nil { // An inner section wins.
			d.optional[w] = open
		}
	}
}

// preset returns the button matching the selected quality fields, or -1.
func (d *desk) preset() int {
	var v [3]int
	for i := range v {
		k := int(send(d.controls[100+i], 0x147, 0, 0))
		if vals := nativeChoices(i); k >= 0 && k < len(vals) {
			v[i] = vals[k]
		}
	}
	for i, p := range qualityPresets {
		if p.values == v {
			return i
		}
	}
	return -1
}
func (d *desk) showPreset() {
	text := "Custom quality."
	if i := d.preset(); i >= 0 {
		text = qualityPresets[i].hint
	}
	d.text(164, text)
	for i := range qualityPresets {
		win("InvalidateRect", d.controls[160+i], 0, 1)
	}
}
func (d *desk) load(c settings) {
	d.loading = true
	d.config = c
	for i, p := range nativeFields(&c) {
		for k, n := range nativeChoices(i) {
			if n == *p {
				send(d.controls[100+i], 0x14e, uintptr(k), 0)
			}
		}
	}
	d.text(120, c.Folder)
	for i, n := range storageLimits {
		if n == c.StorageGB {
			send(d.controls[91], 0x14e, uintptr(i), 0)
		}
	}
	d.loading = false
	d.showPreset()
	d.edited(false, "Everything is applied.")
}

// edited updates the bar that applies or discards Recording changes.
func (d *desk) edited(on bool, note string) {
	d.dirty = on
	d.enable(on, 121, 122)
	d.text(123, note)
}

const unsaved = "Unsaved changes. Applying new capture settings clears the current replay."

func (d *desk) save() {
	c := d.config
	for i, p := range nativeFields(&c) {
		idx := int(send(d.controls[100+i], 0x147, 0, 0))
		vals := nativeChoices(i)
		if idx < 0 || idx >= len(vals) {
			return
		}
		*p = vals[idx]
	}
	c.Folder = strings.TrimSpace(getText(d.controls[120]))
	if c.AudioKbps == 0 {
		c.Mic = 0
	}
	if c.recording() != d.config.recording() && d.current.Seconds > 0 && !d.dialog("Apply these settings and clear the current replay buffer?", 0x124) {
		return
	}
	r := d.call(panelRequest{Action: "apply", Base: d.config, Next: c})
	if r.Error != "" {
		d.dialog(r.Error, 48)
		return
	}
	d.load(r.Config)
	d.text(123, "Settings saved.")
}
func (d *desk) list(id int, names []string) {
	w := d.controls[id]
	send(w, 0x184, 0, 0)
	for _, s := range names {
		user.NewProc("SendMessageW").Call(w, 0x180, 0, uintptr(unsafe.Pointer(wide(s))))
	}
	if len(names) > 0 {
		send(w, 0x186, 0, 0)
	}
}
func (d *desk) library() {
	oldName := d.selected(61, d.listings)
	oldDir := d.listDir
	d.listDir = d.current.Folder
	d.gallery.keys = make(map[string]thumbnailKey)
	files, err := os.ReadDir(d.listDir)
	d.details = d.call(panelRequest{Action: "clips"}).Clips
	d.listings = nil
	total, games := 0, map[string]bool{}
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		if f.Type().IsRegular() && clipName.MatchString(f.Name()) {
			total++
			info := clipDetails(d.details, f.Name())
			if info.Game != "" {
				games[info.Game] = true
			}
			if clipMatches(info, d.filter) {
				d.listings = append(d.listings, f.Name())
			}
		}
	}
	d.showFilters(games)
	d.list(61, d.listings)
	kept := false
	if oldDir == d.listDir && oldName != "" {
		for i, n := range d.listings {
			if n == oldName {
				send(d.controls[61], 0x186, uintptr(i), 0)
				kept = true
				break
			}
		}
	}
	if !kept {
		d.selectClip()
	}
	d.showDetails()
	d.clipMain = total > 0
	d.clipEmpty = total == 0
	d.layoutClips()
	d.text(167, "No clips yet")
	d.text(168, fmt.Sprintf("Press Alt + F%d while playing. Saved replays appear here.", d.current.Config.SaveKey))
	if err != nil {
		d.text(167, "Clips folder unavailable")
		d.text(168, "Check the folder in Settings, or reconnect the drive.")
	}
	d.text(60, fmt.Sprintf("%d clips", total))
	if total == 1 {
		d.text(60, "1 clip")
	}
	if len(d.listings) != total {
		d.text(60, fmt.Sprintf("%d of %d clips", len(d.listings), total))
	}
}
func (d *desk) gameList() {
	previous := d.selected(71, d.games)
	d.games = append([]string(nil), d.current.Games...)
	sort.Strings(d.games)
	labels := make([]string, len(d.games))
	for i, path := range d.games {
		labels[i] = gameLabel(path)
		if _, custom := d.current.Profiles[path]; custom {
			labels[i] += "  ·  Custom"
		}
	}
	d.list(71, labels)
	for i, path := range d.games {
		if path == previous {
			send(d.controls[71], 0x186, uintptr(i), 0)
		}
	}
	d.loadProfile()
}
func (d *desk) selected(id int, items []string) string {
	i := int(send(d.controls[id], 0x188, 0, 0))
	if i < 0 || i >= len(items) {
		return ""
	}
	return items[i]
}
func (d *desk) open(path string) {
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(d.w, 0, uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
	if r <= 32 {
		d.dialog("Windows could not open this file or folder.", 48)
	}
}

func (d *desk) usage() string {
	var total, cpu uint64
	for _, id := range []int{d.current.PID, d.current.CapturePID} {
		if id == 0 {
			continue
		}
		h, err := syscall.OpenProcess(0x1010, false, uint32(id))
		if err != nil {
			continue
		}
		var creation, exit, k, u uint64
		v, _, _ := kernel.NewProc("GetProcessTimes").Call(uintptr(h), uintptr(unsafe.Pointer(&creation)), uintptr(unsafe.Pointer(&exit)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
		if v != 0 {
			cpu += k + u
		}
		var mem [10]uint64
		mem[0] = 80
		kernel.NewProc("K32GetProcessMemoryInfo").Call(uintptr(h), uintptr(unsafe.Pointer(&mem[0])), 80)
		total += mem[2]
		syscall.CloseHandle(h)
	}
	load := "–"
	now := time.Now()
	if d.lastPID == d.current.CapturePID && !d.lastTime.IsZero() && cpu >= d.lastCPU {
		dt := now.Sub(d.lastTime).Seconds()
		if dt > 0.25 {
			load = fmt.Sprintf("%.1f%%", float64(cpu-d.lastCPU)/1e5/dt/float64(runtime.NumCPU()))
		}
	}
	d.lastTime, d.lastCPU, d.lastPID = now, cpu, d.current.CapturePID
	return fmt.Sprintf("Recorder    %s CPU    ·    %.0f MB RAM    ·    %d saves pending", load, float64(total)/1e6, d.current.Pending)
}
func (d *desk) refresh() {
	s := d.current
	c := s.Config
	d.text(3, fmt.Sprintf("Alt + F%d", c.SaveKey))
	switch d.tab {
	case 0:
		c = s.Effective
		d.text(30, statusLine(s.Status))
		d.text(31, fmt.Sprintf("%d:%02d", s.Seconds/60, s.Seconds%60))
		d.text(39, fmt.Sprintf("of %d:%02d", c.Seconds/60, c.Seconds%60))
		game := "Waiting for game"
		if s.Paused {
			game = "Capture paused"
		} else if s.Game != "" && s.Seconds > 0 {
			game = gameLabel(s.Game)
		}
		d.text(38, game)
		// Leave the meter alone between changes.
		if meter := [2]int{s.Seconds, c.Seconds}; meter != d.meter {
			d.meter = meter
			win("InvalidateRect", d.controls[32], 0, 0)
		}
		fps := c.FPS
		if s.EffectiveFPS > 0 {
			fps = s.EffectiveFPS
		}
		d.text(33, fmt.Sprintf("%s  ·  %d FPS  ·  %s", optionName(0, c.Height), fps, s.Encoder))
		if d.expanded {
			d.text(34, fmt.Sprintf("%d Mbps  ·  %s  ·  %.1f MB buffered\r\n%s", c.Mbps, nativeOption(7, c.Codec), float64(s.Bytes)/1e6, d.usage()))
		}
		d.text(35, saveLine(s.Last))
		d.text(37, audioLine(s.Levels))
		if s.Testing {
			d.text(43, "Cancel test")
		} else {
			d.text(43, "Test clip")
		}
		if d.justSaved() {
			d.text(40, "Saved")
		} else {
			d.text(40, fmt.Sprintf("Save replay  ·  Alt + F%d", c.SaveKey))
		}
		if s.Paused {
			d.text(41, "Resume")
		} else {
			d.text(41, "Pause")
		}
		d.enable(s.Seconds > 0, 40)
		d.enable(!s.Paused, 43)
	case 1:
		if d.dirty && d.config != c {
			d.text(123, "Settings changed in the tray. Discard to load them.")
		}
		state := func(id int, name string, on bool) {
			word := "off"
			if on {
				word = "on"
			}
			d.text(id, name+" "+word)
		}
		state(90, "Battery saver", c.BatterySaver)
		state(81, "Daily update check", c.Updates)
		state(82, "Start with Windows", s.Startup)
	case 3:
		d.text(70, fmt.Sprintf("Press Ctrl + Alt + F%d in a game to add or remove it.", c.GameKey))
	}
}
func (d *desk) sync(q panelRequest) {
	if d.busy {
		return
	}
	prev := d.current
	r := d.call(q)
	sort.Strings(r.Games)
	d.current = r
	if prev.Last != r.Last && strings.HasPrefix(r.Last, "Saved ") {
		if d.tab == 0 {
			d.findLatest()
		}
		if !d.motion.still && win("IsIconic", d.w) == 0 {
			d.motion.saved = time.Now()
			d.move()
		}
	}
	if r.Error != "" {
		d.dialog(r.Error, 48)
	}
	if !d.dirty && r.Config != d.config {
		d.load(r.Config)
	}
	if first := len(r.Games) == 0; d.nav == 0 && first != (d.tab == pickPage) {
		d.show(0)
		return
	}
	if d.tab == pickPage {
		d.showRunning()
	}
	if d.tab == 3 && strings.Join(prev.Games, "|") != strings.Join(r.Games, "|") {
		d.gameList()
	}
	if d.tab == 2 && (prev.Last != r.Last || prev.Folder != r.Folder) {
		d.library()
	}
	d.refresh()
}

const settled = 0x7000 // Our own code: a list selection after its mouse click ended.

func (d *desk) action(id, code int) {
	if d.loading || d.busy {
		return
	}
	if (id >= 100 && id < 100+len(nativeFields(&settings{})) && code == 1) || (id == 120 && code == 0x300) {
		if id < 103 {
			d.showPreset()
		}
		if k := int(send(d.controls[115], 0x147, 0, 0)); id == 115 && k > 0 {
			signal(settings{SaveSound: 1}, savedTone(k)) // Preview the choice.
		}
		d.edited(true, unsaved)
		return
	}
	if (id == 71 || id == 91) && code == 1 {
		// The list still holds the mouse here, so a dialog could not be clicked.
		win("PostMessageW", d.w, 0x111, uintptr(settled<<16|id), 0)
		return
	}
	if id == 71 && code == settled {
		if next := d.selected(71, d.games); d.profileDirty && next != d.profileName {
			keep := !d.dialog("Discard the unsaved changes for "+gameLabel(d.profileName)+"?", 0x124)
			for i, path := range d.games {
				if keep && path == d.profileName {
					send(d.controls[71], 0x186, uintptr(i), 0)
				}
			}
			if keep {
				return
			}
		} else if d.profileDirty {
			return
		}
		d.loadProfile()
		return
	}
	if id == 91 && code == settled {
		d.setLimit()
		return
	}
	if id == 1 && code == 0 { // Enter in a text field runs the button beside it.
		switch win("GetFocus") {
		case d.controls[155]:
			id = 156
		case d.controls[65], d.controls[66]:
			id = 67
		case d.controls[120]:
			if d.dirty {
				id = 121
			}
		case d.controls[61]:
			id = 62
		case d.controls[171]:
			id = 173
		}
	}
	if id == 171 && code == 1 {
		d.enable(d.selected(171, d.running) != "", 173)
		return
	}
	if id == 171 && code == 2 {
		id, code = 173, 0
	}
	if id >= 130 && id < 135 && code == 1 {
		d.profileDirty = true
		d.text(77, "Unsaved changes.")
		return
	}
	if id == 61 && code == 1 {
		if d.playback.active() && d.playback.name == d.selected(61, d.listings) {
			return // A click on the playing clip must not stop it.
		}
		d.selectClip()
		return
	}
	if id == 154 && code == 1 {
		if i := int(send(d.controls[154], 0x147, 0, 0)); i >= 0 && i < len(d.filters) {
			d.filter = d.filters[i]
			d.library()
		}
		return
	}
	if id == 61 && code == 2 {
		id = 62
		code = 0
	}
	if id == 140 && code == 1 { // The first click of a double click already toggled playback.
		d.playAction(62)
		id, code = 149, 0
	}
	if code != 0 {
		return
	}
	switch id {
	case 14:
		win("ShowWindow", d.w, 6)
	case 15:
		win("PostMessageW", d.w, 16, 0, 0)
	case 45, 46:
		d.watchLatest()
	case 140:
		d.playAction(62)
	case 10, 11, 12, 13:
		d.show(id - 10)
	case 180, 181, 182, 183:
		d.part = id - 180
		d.show(1)
	case 44:
		d.expanded = !d.expanded
		d.text(44, "Show details")
		if d.expanded {
			d.text(44, "Hide details")
		}
		d.show(0)
	case 160, 161, 162:
		for i, v := range qualityPresets[id-160].values {
			for k, n := range nativeChoices(i) {
				if n == v {
					send(d.controls[100+i], 0x14e, uintptr(k), 0)
				}
			}
		}
		d.showPreset()
		d.edited(true, unsaved)
	case 124:
		d.dialog("Adaptive recording lowers recording FPS when Replay150 repeatedly falls behind. This can reduce load, but motion may look less smooth.\n\n60 or 45 FPS drops to 30. 30 drops to 24. At 24 there is no change. Resolution, bitrate and game settings stay the same.\n\nAfter about a minute of steady capture, Replay150 tries your selected FPS once per buffer. Each switch can leave a brief gap. Completed replay segments stay available.", 0x40)
	case 40:
		d.sync(panelRequest{Action: "save"})
	case 41:
		if d.current.Paused || d.dialog("Pause capture and clear the current buffer?", 0x124) {
			d.sync(panelRequest{Action: "pause"})
		}
	case 43:
		if d.current.Testing {
			d.sync(panelRequest{Action: "cancelTest"})
		} else if d.dialog("Switch to a remembered game within 90 seconds and stay there for 10 seconds. Replay150 saves a test MP4 using your current recording and audio settings. The replay buffer stays intact.", 0x124) {
			d.sync(panelRequest{Action: "test"})
		}
	case 159, 165:
		if d.clipPanel == id {
			id = 0
		}
		d.clipPanel = id
		d.layoutClips()
		d.text(68, "")
		if id == 159 {
			d.text(68, trimHint)
		}
	case 64, 166:
		d.open(d.current.Folder)
	case 151, 152:
		d.markTrim(id)
	case 156, 157:
		d.editClip(id == 157)
	case 158:
		d.deleteClip()
	case 62, 141, 142, 145, 146, 149:
		d.playAction(id)
	case 148:
		path, err := panelClip(d.listDir, d.selected(61, d.listings))
		if err != nil {
			d.dialog(err.Error(), 48)
			return
		}
		d.open(path)
	case 67:
		name := d.selected(61, d.listings)
		start, a := strconv.ParseFloat(strings.TrimSpace(getText(d.controls[65])), 64)
		end, b := strconv.ParseFloat(strings.TrimSpace(getText(d.controls[66])), 64)
		if a != nil || b != nil || name == "" {
			d.dialog("Select a clip and enter both times in seconds.", 48)
			return
		}
		q := panelRequest{Action: "trim", Base: settings{Folder: d.current.Config.Folder}, Name: name, Start: start, End: end}
		d.busy = true
		d.text(68, "Saving trimmed copy...")
		win("EnableWindow", d.controls[67], 0)
		go func() { d.trimDone <- d.call(q) }()
	case 78:
		d.show(pickPage)
	case 174:
		d.show(3)
	case 173:
		path := d.selected(171, d.running)
		if path == "" {
			return
		}
		back := d.nav
		d.sync(panelRequest{Action: "add", Name: path})
		if d.current.Error == "" && d.tab == pickPage {
			d.show(back)
		}
	case 75, 76:
		d.saveProfile(id == 76)
	case 72:
		path := d.selected(71, d.games)
		if path != "" && d.dialog("Remove "+gameLabel(path)+"? Its saved clips stay. Its buffered replay and custom settings are cleared.", 0x124) {
			d.profileDirty = false
			d.sync(panelRequest{Action: "remove", Name: path})
			d.gameList()
		}
	case 80:
		d.text(83, "Replay150 shows the result in a separate message.")
		d.sync(panelRequest{Action: "update"})
	case 81:
		d.toggle(func(c *settings) { c.Updates = !c.Updates })
	case 82:
		d.sync(panelRequest{Action: "startup"})
	case 90:
		d.toggle(func(c *settings) { c.BatterySaver = !c.BatterySaver })
	case 93:
		d.sync(panelRequest{Action: "diagnostics"})
		if d.current.Error == "" {
			d.open(home)
		}
	case 121:
		d.save()
		d.sync(panelRequest{})
	case 122:
		d.load(d.current.Config)
	}
}

// toggle changes one App setting at once and keeps unapplied Recording edits.
func (d *desk) toggle(change func(*settings)) {
	base := d.current.Config
	next := base
	change(&next)
	pending := d.dirty && d.config == base
	if pending {
		d.config = next // The recorder reports this back during sync.
	}
	if d.sync(panelRequest{Action: "apply", Base: base, Next: next}); pending && d.current.Error != "" {
		d.config = base
	}
	for _, id := range []int{81, 90} {
		win("InvalidateRect", d.controls[id], 0, 0)
		d.move()
	}
}
func (d *desk) setLimit() {
	w := d.controls[91]
	i := int(send(w, 0x147, 0, 0))
	now := d.current.Config.StorageGB
	if i < 0 || i >= len(storageLimits) || storageLimits[i] == now {
		return
	}
	n := storageLimits[i]
	if n == 0 || d.dialog(fmt.Sprintf("Set a %d GB limit? After the next save, Replay150 can permanently delete older managed clips, including test clips. Move anything you want to keep to another folder first.", n), 0x134) {
		d.toggle(func(c *settings) { c.StorageGB = n })
	}
	for i, n := range storageLimits { // Show what is really in force.
		if n == d.current.Config.StorageGB {
			send(w, 0x14e, uintptr(i), 0)
		}
	}
}
func fillArea(dc uintptr, r rect, color uintptr) {
	// The stock brush avoids creating a GDI object for every rectangle.
	paint("SetDCBrushColor", dc, color)
	user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), paint("GetStockObject", 18))
}
func (d *desk) draw(item *drawItem) {
	id := int(item.id)
	if id == 61 || id == 140 || id == 45 {
		d.drawClip(item)
		return
	}
	if item.kind == 2 || item.kind == 3 {
		d.drawRow(item)
		return
	}
	if id == 32 {
		d.drawMeter(item)
		return
	}
	d.drawButton(item)
}
func studioProc(w, msg, a, b uintptr) uintptr {
	d := windowUI
	switch msg {
	case 0x83, 0x85: // No Windows frame: the page is the whole window.
		return 0
	case 0x86:
		return win("DefWindowProcW", w, msg, a, ^uintptr(0)) // Do not repaint a frame.
	case 0x84: // Empty space at the top and in the navigation pane drags the window.
		var r rect
		win("GetWindowRect", w, uintptr(unsafe.Pointer(&r)))
		x, y := int(int16(b))-int(r.left), int(int16(b>>16))-int(r.top)
		if y < d.px(70) || x < d.px(180) {
			return 2
		}
		return 1
	case pictureReady:
		d.playback.waiting.Store(false)
		if d.tab == 2 {
			win("InvalidateRect", d.controls[140], 0, 0)
			win("UpdateWindow", d.controls[140])
		}
		return 0
	case 0x2c:
		if a == 61 && b != 0 {
			*(*uint32)(unsafe.Pointer(b + 16)) = uint32(d.px(clipRow))
			return 1
		}
	case 0x14:
		d.page.image.put(a, 0, 0)
		return 1
	case 0x138:
		if d.muted[b] {
			return d.clear(a, b, mutedColor)
		}
		return d.clear(a, b, textColor)
	case 0x133, 0x134: // Text fields, lists and the lists that drop-downs open.
		paint("SetBkColor", a, wellColor)
		paint("SetTextColor", a, textColor)
		return d.wellBrush
	case 0x114:
		if b != 0 && b == d.controls[150] {
			d.scrub(int(a & 0xffff))
			return 0
		}
		if b != 0 && b == d.controls[153] {
			d.playback.level(int(send(b, 0x400, 0, 0)), d.playback.muted)
			return 0
		}
	case 0x2b:
		if b != 0 {
			d.draw((*drawItem)(unsafe.Pointer(b)))
			return 1
		}
	case 0x111:
		if a&0xffff == 2 { // Escape closes an open tool, never the window.
			if d.tab == 2 && d.clipLarge && !d.busy {
				d.action(149, 0)
			} else if d.tab == 2 && d.clipPanel != 0 && !d.busy {
				d.action(d.clipPanel, 0)
			}
			return 0
		}
		d.action(int(a&0xffff), int(a>>16))
		return 0
	case 0x113:
		if a == motionTimer {
			d.step()
			return 0
		}
		if a == 2 {
			d.nextThumbnail()
			if d.tab == 2 {
				d.pollPlayback()
			}
			return 0
		}
		d.unhover()
		if d.busy {
			select {
			case r := <-d.trimDone:
				d.busy = false
				win("EnableWindow", d.controls[67], 1)
				if r.Error != "" {
					d.text(68, r.Error)
				} else {
					d.text(68, "Trimmed copy saved.")
					d.library()
				}
			default:
			}
		} else if win("IsIconic", w) == 0 {
			d.sync(panelRequest{})
		}
		return 0
	case 16:
		if d.dirty && !d.dialog("Discard unapplied changes and close Studio?", 0x124) {
			return 0
		}
		d.gallery.abort()
		d.stopPlayback()
		win("DestroyWindow", w)
		return 0
	case 2:
		win("PostQuitMessage", 0)
		return 0
	}
	return win("DefWindowProcW", w, msg, a, b)
}
func nativeStudio() {
	runtime.LockOSThread()
	defer func() {
		if e := recover(); e != nil {
			ask(fmt.Sprint(e), 16)
		}
	}()
	ole := syscall.NewLazyDLL("ole32.dll")
	if hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2); int32(hr) >= 0 {
		defer ole.NewProc("CoUninitialize").Call()
	}
	// The recorder process is untouched; only this window opts out of bitmap stretching.
	win("SetProcessDPIAware")
	dc := win("GetDC", 0)
	dpi := int(paint("GetDeviceCaps", dc, 88)) // LOGPIXELSX
	win("ReleaseDC", 0, dc)
	if dpi < 96 {
		dpi = 96
	}
	bars := [2]uint32{8, 4} // Trackbar class for the seek control.
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&bars)))
	d := &desk{dpi: dpi, in: json.NewDecoder(os.Stdin), out: json.NewEncoder(os.Stdout), trimDone: make(chan panelState, 1)}
	defer d.playback.close()
	windowUI = d
	d.current = d.call(panelRequest{})
	d.instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	d.wellBrush = paint("CreateSolidBrush", wellColor)
	name := wide(panelClass)
	wc := winClass{instance: d.instance, proc: syscall.NewCallback(studioProc), cursor: win("LoadCursorW", 0, 32512), name: uintptr(unsafe.Pointer(name))}
	wc.size = uint32(unsafe.Sizeof(wc))
	if v, _, e := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); v == 0 {
		panic(e)
	}
	sheetName := wide(sheetClass)
	wc.proc, wc.name = syscall.NewCallback(sheetProc), uintptr(unsafe.Pointer(sheetName))
	wc.style = 0x20000 // Drop shadow.
	if v, _, e := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); v == 0 {
		panic(e)
	}
	const style = 0x02ca0000
	// Small screens at a high display scale would cut off the bottom of the window.
	var area rect
	if win("SystemParametersInfoW", 0x30, 0, uintptr(unsafe.Pointer(&area)), 0) != 0 {
		d.dpi = fitScale(d.dpi, int(area.right-area.left), int(area.bottom-area.top))
	}
	frame := rect{0, 0, int32(d.px(pageWidth)), int32(d.px(pageHeight))}
	width, height := int(frame.right-frame.left), int(frame.bottom-frame.top)
	x := (int(win("GetSystemMetrics", 0)) - width) / 2
	y := (int(win("GetSystemMetrics", 1)) - height) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	w, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wide("Replay150 Studio"))), style, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, d.instance, 0)
	runtime.KeepAlive(name)
	if w == 0 {
		panic(err)
	}
	d.w = w
	d.drawScene()
	darkTitle(w)
	d.shapeWindow(width, height)
	d.setUpPlayer()
	d.setUpMotion()
	d.build()
	d.load(d.current.Config)
	d.show(0)
	send(w, 0x127, 3, 0) // Follow the Windows setting for when to show focus.
	win("SetTimer", w, 1, 1000, 0)
	win("ShowWindow", w, 5)
	win("SetForegroundWindow", w)
	win("UpdateWindow", w)
	var m [8]uintptr
	for {
		v, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(v) <= 0 {
			return
		}
		d.dispatch(w, &m)
	}
}
