package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var gdi = syscall.NewLazyDLL("gdi32.dll")

func win(name string, a ...uintptr) uintptr   { v, _, _ := user.NewProc(name).Call(a...); return v }
func paint(name string, a ...uintptr) uintptr { v, _, _ := gdi.NewProc(name).Call(a...); return v }
func send(w, msg, a, b uintptr) uintptr       { return win("SendMessageW", w, msg, a, b) }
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

	fieldBrush                                   uintptr
	railBrush                                    uintptr
	hot                                          uintptr          // Button under the pointer.
	muted                                        map[uintptr]bool // Supporting text.
	rail                                         map[uintptr]bool // Text on the navigation rail.
	buttons                                      map[uintptr]bool
	meter                                        [2]int // Buffered and total seconds last drawn on the ruler.
	w, instance, bg, normal, bold, heading, hero uintptr
	tabs                                         [7][]uintptr
	nav                                          int // Highlighted page. The game picker has no button of its own.
	running                                      []string
	canCancel                                    bool
	clipMain, clipEmpty, clipTrim, clipMore      bool // Visible Clips sections, derived in layoutClips.
	clipTrack                                    bool
	clipPanel                                    int // 0, 159 for trim or 165 for more.
	tab                                          int
	controls                                     map[int]uintptr
	config                                       settings
	current                                      panelState
	listings, games                              []string
	details                                      map[string]clipInfo
	filter                                       string
	filters                                      []string
	optional                                     map[uintptr]*bool // Controls shown only while their section is open.
	advanced, basic, expanded                    bool
	listDir                                      string
	dirty, loading, busy                         bool
	in                                           *json.Decoder
	out                                          *json.Encoder
	trimDone                                     chan panelState
	lastCPU                                      uint64
	lastTime                                     time.Time
	lastPID                                      int
}

var windowUI *desk

const (
	paper      = 0x201b17
	textColor  = 0xf5f3f1
	mint       = 0xbcebc2
	mutedColor = 0xb9afa6
)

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
		d.rail[v] = true
		win("ShowWindow", v, 5)
	} else {
		d.tabs[tab] = append(d.tabs[tab], v)
	}
	if id != 0 {
		d.controls[id] = v
	}
	if class == "COMBOBOX" {
		send(v, 0x153, ^uintptr(0), uintptr(d.px(23)))
		send(v, 0x153, 0, uintptr(d.px(28)))
		darkCombo(v)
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
	d.buttons[d.add(t, id, "BUTTON", s, 0x1000b, x, y, w, 37, d.bold)] = true
}
func (d *desk) edit(t, id int, s string, x, y, w int) {
	v := d.add(t, id, "EDIT", s, 0x810080, x, y, w, 28, 0)
	send(v, 0xd3, 3, uintptr(d.px(6))*0x10001)
	send(v, 0xc5, 1024, 0)
}
func (d *desk) text(id int, s string) {
	if w := d.controls[id]; getText(w) != s {
		setText(w, s)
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
		win("EnableWindow", w, v)
	}
}
func (d *desk) dialog(s string, flags uintptr) bool {
	v, _, _ := user.NewProc("MessageBoxW").Call(d.w, uintptr(unsafe.Pointer(wide(s))), uintptr(unsafe.Pointer(wide("Replay150 Studio"))), flags)
	return v == 6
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
	for i := range d.tabs {
		d.reveal(i)
		if i < 6 {
			win("InvalidateRect", d.controls[10+i], 0, 1)
		}
	}
	if n == pickPage {
		d.running = nil
		d.showRunning()
	}
	if n == 2 {
		win("SetTimer", d.w, 2, 240, 0)
		d.library()
	}
	if n == 3 {
		d.gameList()
	}
	d.refresh()
}

// section ties every control the callback adds on one page to a visibility flag.
func (d *desk) section(tab int, open *bool, build func()) {
	n := len(d.tabs[tab])
	build()
	for _, w := range d.tabs[tab][n:] {
		d.optional[w] = open
	}
}
func (d *desk) build() {
	d.controls = map[int]uintptr{}
	d.optional = map[uintptr]*bool{}
	d.muted = map[uintptr]bool{}
	d.rail = map[uintptr]bool{}
	d.buttons = map[uintptr]bool{}
	d.basic = true
	d.normal = typeface(d.px(16), 400)
	d.bold = typeface(d.px(16), 600)
	d.heading = typeface(d.px(28), 600)
	d.hero = typeface(d.px(44), 600)
	d.label(-1, 1, "Replay150", 24, 24, 164, 44, d.heading)
	for i, title := range []string{"Overview", "Recording", "Clips", "Games", "Updates", "Tools"} {
		d.button(-1, 10+i, title, 0, 92+i*40, railWidth)
		d.label(i, 0, title, 216, 26, 405, 44, d.heading)
	}
	d.caption(-1, 0, "Save replay", 24, 470, 160, 24)
	d.label(-1, 3, "", 24, 494, 160, 26, d.bold)
	d.caption(-1, 2, currentVersion, 24, 536, 160, 26)
	d.label(0, 30, "", 218, 86, 620, 26, d.bold)
	d.label(0, 31, "", 216, 134, 300, 62, d.hero)
	d.muted[d.add(0, 39, "STATIC", "", 0x82, 538, 170, 300, 26, 0)] = true
	d.add(0, 32, "STATIC", "", 0xd, 218, 205, 620, 19, 0)
	d.button(0, 40, "Save replay", 218, 246, 186)
	d.button(0, 41, "Pause and clear", 416, 246, 210)
	d.button(0, 42, "Open clips", 638, 246, 200)
	for i, row := range []struct {
		id   int
		name string
	}{{38, "Game"}, {33, "Quality"}, {37, "Audio"}, {35, "Last save"}} {
		d.caption(0, 0, row.name, 218, 310+i*30, 100, 26)
		d.label(0, row.id, "", 322, 310+i*30, 516, 26+i/3*18, 0) // Save errors can need two lines.
	}
	d.button(0, 44, "Show details", 218, 460, 186)
	d.section(0, &d.expanded, func() { d.caption(0, 34, "", 218, 510, 620, 48) })
	d.button(0, 43, "Test clip (10 s)", 635, 24, 203)
	d.button(1, 163, "Advanced settings", 630, 24, 208)
	d.fields()
	d.galleryControls()
	d.pickerControls()
	d.profileControls()
	d.label(4, 0, "Replay150 Studio  "+currentVersion, 218, 98, 620, 40, d.heading)
	d.caption(4, 0, "Check GitHub for newer releases. You choose whether to download and restart. Automatic checks only notify you.", 218, 164, 615, 72)
	d.button(4, 80, "Check for updates", 218, 248, 220)
	d.button(4, 81, "", 452, 248, 386)
	d.label(4, 0, "Windows sign-in", 218, 333, 620, 32, d.bold)
	d.caption(4, 0, "Start the recorder in the tray. This window only opens when requested.", 218, 375, 620, 55)
	d.button(4, 82, "", 218, 443, 300)
	d.caption(4, 83, "", 218, 509, 615, 54)
	d.label(5, 0, "Battery saver", 218, 85, 400, 28, d.bold)
	d.caption(5, 0, "Caps capture at 30 FPS on battery. Switching power can leave a brief gap.", 218, 120, 620, 48)
	d.button(5, 90, "", 218, 164, 270)
	d.label(5, 0, "Automatic cleanup", 218, 225, 535, 28, d.bold)
	d.caption(5, 0, "After saving, permanently remove the oldest managed clips above the limit. Only clips saved with cleanup on are managed. The newest clip is kept.", 218, 259, 620, 62)
	combo := d.add(5, 91, "COMBOBOX", "", 0x210003, 218, 326, 216, 240, d.normal)
	for _, n := range storageLimits {
		title := "Off"
		if n > 0 {
			title = fmt.Sprintf("%d GB", n)
		}
		user.NewProc("SendMessageW").Call(combo, 0x143, 0, uintptr(unsafe.Pointer(wide(title))))
	}
	d.button(5, 92, "Apply limit", 448, 322, 155)
	d.caption(5, 94, "", 616, 330, 225, 34)
	d.label(5, 0, "Diagnostics", 218, 393, 600, 26, d.bold)
	d.caption(5, 0, "Save a local report with settings and recent recorder events. No media, game names or paths are included. Nothing is uploaded.", 218, 428, 620, 60)
	d.button(5, 93, "Export diagnostics", 218, 505, 252)
}
func (d *desk) fields() {
	names := []string{"Resolution", "Frame rate", "Bitrate", "Replay length", "Audio bitrate", "Mouse cursor", "Encoder", "Codec", "Audio source", "Microphone", "Buffer limit", "Save notification", "Save shortcut", "Game shortcut", "Adaptive recording", "Save sound", "Picture shape"}
	field := func(i, slot, top int) {
		x, y := 218+slot%3*212, top+slot/3*69
		d.caption(1, 0, names[i], x, y, 202, 22)
		w := d.add(1, 100+i, "COMBOBOX", "", 0x210003, x, y+23, 200, 290, d.normal)
		for _, v := range nativeChoices(i) {
			label := nativeOption(i, v)
			user.NewProc("SendMessageW").Call(w, 0x143, 0, uintptr(unsafe.Pointer(wide(label))))
		}
	}
	d.section(1, &d.basic, func() {
		d.caption(1, 0, "Quality", 218, 77, 202, 22)
		for i, p := range qualityPresets {
			d.button(1, 160+i, p.name, 218+i*212, 100, 200)
		}
		d.caption(1, 164, "", 218, 145, 620, 24)
		for slot, i := range []int{3, 4, 8, 9, 11, 15, 12, 13, 16} {
			field(i, slot, 184)
		}
	})
	d.section(1, &d.advanced, func() {
		for slot, i := range []int{0, 1, 2, 6, 7, 5, 10, 14} {
			field(i, slot, 77)
		}
		d.button(1, 124, "How adaptive works", 642, 233, 200)
	})
	d.caption(1, 0, "Clips folder  ·  Leave blank for Videos", 218, 424, 620, 22)
	d.edit(1, 120, "", 218, 451, 620)
	d.button(1, 121, "Apply", 218, 498, 116)
	d.button(1, 122, "Reload", 346, 498, 110)
	d.caption(1, 123, "", 472, 496, 370, 72)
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
	text := "Custom quality. See Advanced settings."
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
	d.dirty = false
	d.showPreset()
	d.text(123, "Desktop audio includes calls. Capture changes clear the buffer.")
}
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
	d.text(168, fmt.Sprintf("Press Alt + F%d while playing. Your saved replays appear here.", d.current.Config.SaveKey))
	if err != nil {
		d.text(167, "Clips folder unavailable")
		d.text(168, "Check the folder in Recording, or reconnect the drive.")
	}
	d.text(60, fmt.Sprintf("%d clips", total))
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
			labels[i] += "  ·  Custom settings"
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
		label := s.Status
		if label == "" {
			label = "Starting recorder..."
		}
		d.text(30, label)
		d.text(31, fmt.Sprintf("%d:%02d", s.Seconds/60, s.Seconds%60))
		d.text(39, fmt.Sprintf("of %d:%02d", c.Seconds/60, c.Seconds%60))
		game := "Waiting for game"
		if s.Paused {
			game = "Capture paused"
		} else if s.Game != "" && s.Seconds > 0 {
			game = gameLabel(s.Game)
		}
		d.text(38, game)
		// The ruler is the only drawing on this page. Leave it alone between changes.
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
		d.text(35, s.Last)
		d.text(37, s.Levels)
		if s.Testing {
			d.text(43, "Cancel test")
		} else {
			d.text(43, "Test clip (10 s)")
		}
		d.text(40, fmt.Sprintf("Save    Alt + F%d", c.SaveKey))
		if s.Paused {
			d.text(41, "Resume capture")
		} else {
			d.text(41, "Pause and clear")
		}
		d.enable(s.Seconds > 0, 40)
		d.enable(!s.Paused, 43)
	case 1:
		if d.dirty && d.config != c {
			d.text(123, "Settings changed elsewhere. Reload before applying.")
		}
	case 3:
		d.text(70, fmt.Sprintf("%d remembered  ·  Press Ctrl + Alt + F%d in a game to add or remove it.", len(s.Games), c.GameKey))
	case 5:
		if c.BatterySaver {
			d.text(90, "Turn off battery saver")
		} else {
			d.text(90, "Turn on battery saver")
		}
		label := "Off"
		if c.StorageGB > 0 {
			label = fmt.Sprintf("%d GB", c.StorageGB)
		}
		d.text(94, "Current limit    "+label)
	case 4:
		if c.Updates {
			d.text(81, "Turn off automatic checks")
		} else {
			d.text(81, "Turn on automatic checks")
		}
		if s.Startup {
			d.text(82, "Turn off start at sign-in")
		} else {
			d.text(82, "Turn on start at sign-in")
		}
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
func (d *desk) action(id, code int) {
	if d.loading || d.busy {
		return
	}
	if (id >= 100 && id < 100+len(nativeFields(&settings{})) && code == 1) || (id == 120 && code == 0x300) {
		d.dirty = true
		if id < 103 {
			d.showPreset()
		}
		if id == 115 && send(d.controls[115], 0x147, 0, 0) == 1 {
			signal(settings{SaveSound: 1}, savedTone) // Preview the choice.
		}
		d.text(123, "Unsaved changes. Apply to update the recorder.")
		return
	}
	if id == 71 && code == 1 {
		d.loadProfile()
		return
	}
	if id == 171 && code == 1 {
		d.enable(d.selected(171, d.running) != "", 173)
		return
	}
	if id == 171 && code == 2 {
		id, code = 173, 0
	}
	if id >= 130 && id < 135 && code == 1 {
		d.text(77, "Unsaved profile. Save before selecting another game.")
		return
	}
	if id == 61 && code == 1 {
		if d.playback.player != 0 && d.playback.name == d.selected(61, d.listings) {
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
	if code != 0 {
		return
	}
	switch id {
	case 10, 11, 12, 13, 14, 15:
		d.show(id - 10)
	case 44:
		d.expanded = !d.expanded
		d.text(44, "Show details")
		if d.expanded {
			d.text(44, "Hide details")
		}
		d.show(0)
	case 163:
		d.advanced = !d.advanced
		d.basic = !d.advanced
		d.text(163, "Advanced settings")
		if d.advanced {
			d.text(163, "Basic settings")
		}
		d.show(1)
	case 160, 161, 162:
		for i, v := range qualityPresets[id-160].values {
			for k, n := range nativeChoices(i) {
				if n == v {
					send(d.controls[100+i], 0x14e, uintptr(k), 0)
				}
			}
		}
		d.dirty = true
		d.showPreset()
		d.text(123, "Unsaved changes. Apply to update the recorder.")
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
	case 42, 64, 166:
		d.open(d.current.Folder)
	case 151, 152:
		d.markTrim(id)
	case 156, 157:
		d.editClip(id == 157)
	case 158:
		d.deleteClip()
	case 62, 141, 142, 145, 146:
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
		if path != "" && d.dialog("Remove "+filepath.Base(path)+" and clear its buffered replay?", 0x124) {
			d.sync(panelRequest{Action: "remove", Name: path})
			d.gameList()
		}
	case 73:
		d.sync(panelRequest{})
		d.gameList()
	case 80:
		d.text(83, "Check the Replay150 update dialog for the result.")
		d.sync(panelRequest{Action: "update"})
	case 81:
		if d.dirty {
			d.dialog("Apply or reload your Recording changes first.", 48)
			return
		}
		c := d.current.Config
		c.Updates = !c.Updates
		d.sync(panelRequest{Action: "apply", Base: d.current.Config, Next: c})
	case 82:
		d.sync(panelRequest{Action: "startup"})
	case 90, 92:
		if d.dirty {
			d.dialog("Apply or reload Recording changes first.", 48)
			return
		}
		c := d.current.Config
		if id == 90 {
			c.BatterySaver = !c.BatterySaver
		} else {
			i := int(send(d.controls[91], 0x147, 0, 0))
			if i < 0 || i >= len(storageLimits) {
				return
			}
			c.StorageGB = storageLimits[i]
			if c.StorageGB > 0 && c.StorageGB != d.current.Config.StorageGB && !d.dialog(fmt.Sprintf("Set a %d GB limit? After the next save Replay150 can permanently delete older managed clips, including test clips. Move anything you want to keep to another folder first.", c.StorageGB), 0x134) {
				return
			}
		}
		d.sync(panelRequest{Action: "apply", Base: d.current.Config, Next: c})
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
func fillArea(dc uintptr, r rect, color uintptr) {
	// The stock brush avoids creating a GDI object for every rectangle.
	paint("SetDCBrushColor", dc, color)
	user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), paint("GetStockObject", 18))
}
func (d *desk) draw(item *drawItem) {
	id := int(item.id)
	r := item.bounds
	dc := item.dc
	if id == 61 || id == 140 {
		d.drawClip(item)
		return
	}
	if item.kind == 2 || item.kind == 3 {
		d.drawRow(item)
		return
	}
	if id == 32 {
		width := r.right - r.left
		fillArea(dc, r, paper)
		bar := r
		bar.top += int32(d.px(10))
		fillArea(dc, bar, 0x453c34)
		for i := int32(0); i <= 40; i++ {
			x := r.left + (width-1)*i/40
			top := r.top + int32(d.px(6))
			if i%5 == 0 {
				top = r.top
			}
			fillArea(dc, rect{x, top, x + int32(d.px(1)), r.top + int32(d.px(9))}, mutedColor)
		}
		r = bar
		if d.current.Config.Seconds > 0 {
			r.right = r.right * int32(d.current.Seconds) / int32(d.current.Config.Seconds)
			fillArea(dc, r, mint)
		}
		return
	}
	bg, fg, font, flags := uintptr(raised), uintptr(textColor), d.normal, uintptr(0x825)
	text := r
	nav := id >= 10 && id < 16
	chosen := id == d.clipPanel && id != 0 || id >= 160 && id < 163 && id-160 == d.preset()
	// One filled button per page: the thing most people came to do.
	primary := id == 40 || id == 62 || id == 75 || id == 80 || id == 93 || id == 121 || id == 173
	hot := item.window == d.hot
	switch {
	case nav:
		bg, fg, flags = railColor, mutedColor, 0x824
		text.left += int32(d.px(24))
		if id == d.nav+10 {
			bg, fg, font = paper, textColor, d.bold
		} else if hot {
			bg, fg = raised, textColor
		}
	case primary:
		bg, fg, font = mint, paper, d.bold
		if hot {
			bg = mintHot
		}
	case hot:
		bg = raisedHot
	}
	if item.itemState&1 != 0 { // Pressed
		bg, fg = pressed, textColor
	}
	if item.itemState&4 != 0 { // ODS_DISABLED
		bg, fg, font = 0x28221d, 0x6d645c, d.normal
	}
	fillArea(dc, r, bg)
	// The same bar marks the current page and the current choice.
	mark := int32(d.px(3))
	if nav && id == d.nav+10 {
		fillArea(dc, rect{r.left, r.top, r.left + mark, r.bottom}, mint)
	}
	if chosen {
		fillArea(dc, rect{r.left, r.bottom - mark, r.right, r.bottom}, mint)
	}
	d.write(dc, text, getText(item.window), fg, font, flags)
	if item.itemState&0x210 == 16 { // Focused, and moving by keyboard.
		ring := uintptr(mint)
		if bg == mint || bg == mintHot {
			ring = paper
			inset := int32(d.px(2))
			r = rect{r.left + inset, r.top + inset, r.right - inset, r.bottom - inset}
		}
		d.frame(dc, r, ring, int32(d.px(2)))
	}
}
func studioProc(w, msg, a, b uintptr) uintptr {
	d := windowUI
	switch msg {
	case 0x2c:
		if a == 61 && b != 0 {
			*(*uint32)(unsafe.Pointer(b + 16)) = uint32(d.px(58))
			return 1
		}
	case 0x14:
		var r rect
		win("GetClientRect", w, uintptr(unsafe.Pointer(&r)))
		edge := int32(d.px(railWidth))
		fillArea(a, rect{0, 0, edge, r.bottom}, railColor)
		fillArea(a, rect{edge, 0, r.right, r.bottom}, paper)
		return 1
	case 0x138:
		paint("SetBkColor", a, paper)
		paint("SetTextColor", a, textColor)
		if d.muted[b] {
			paint("SetTextColor", a, mutedColor)
		}
		if d.rail[b] {
			paint("SetBkColor", a, railColor)
			return d.railBrush
		}
		return d.bg
	case 0x133:
		paint("SetBkColor", a, fieldColor)
		paint("SetTextColor", a, textColor)
		return d.fieldBrush
	case 0x134: // List boxes and the drop-downs combo boxes forward here.
		paint("SetBkColor", a, railColor)
		paint("SetTextColor", a, textColor)
		return d.railBrush
	case 0x114:
		if b != 0 && b == d.controls[150] {
			d.scrub(int(a & 0xffff))
			return 0
		}
		if b != 0 && b == d.controls[153] {
			d.playback.volume = int(send(b, 0x400, 0, 0))
			d.playback.sound()
			return 0
		}
	case 0x2b:
		if b != 0 {
			d.draw((*drawItem)(unsafe.Pointer(b)))
			return 1
		}
	case 0x111:
		if a&0xffff == 2 {
			win("PostMessageW", w, 16, 0, 0)
			return 0
		}
		d.action(int(a&0xffff), int(a>>16))
		return 0
	case 0x113:
		if a == 2 {
			if d.tab == 2 {
				d.nextThumbnail()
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
	d.bg = paint("CreateSolidBrush", paper)
	d.fieldBrush = paint("CreateSolidBrush", fieldColor)
	d.railBrush = paint("CreateSolidBrush", railColor)
	name := wide(panelClass)
	wc := winClass{instance: d.instance, proc: syscall.NewCallback(studioProc), cursor: win("LoadCursorW", 0, 32512), brush: d.bg, name: uintptr(unsafe.Pointer(name))}
	wc.size = uint32(unsafe.Sizeof(wc))
	if v, _, e := user.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); v == 0 {
		panic(e)
	}
	const style = 0x02ca0000
	frame := rect{0, 0, int32(d.px(872)), int32(d.px(581))}
	user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0)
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
	darkTitle(w)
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
		d.track(m[0], uint32(m[1]))
		if hit, _, _ := user.NewProc("IsDialogMessageW").Call(w, uintptr(unsafe.Pointer(&m))); hit == 0 {
			user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}
