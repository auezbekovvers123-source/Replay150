package main

import (
	"fmt"
	"unsafe"
)

// Window layout at 96 DPI. A page is a title and at most three surfaces.
const (
	pageWidth, pageHeight = 900, 600
	left, right           = 196, 884 // Content edges. The navigation pane sits to the left.
)

// Pages in navigation order. Buttons use 10 + page.
var pages = []struct {
	page  int
	title string
}{{0, "Home"}, {2, "Clips"}, {3, "Games"}, {1, "Settings"}}

var settingParts = []string{"Recording", "Audio and keys", "Advanced", "App"}

type surface struct {
	x, y, w, h int
	well       bool
}

// surfaces lists what the current page draws behind its controls.
func (d *desk) surfaces() []surface {
	s := []surface{{12, 12, 168, 576, false}}
	switch d.tab {
	case 0:
		s = append(s, surface{left, 76, 688, 228, false}, surface{left, 318, 688, 270, false})
	case 1:
		s = append(s, surface{left, 70, 688, 50, false})
		if d.part == 3 {
			s = append(s, surface{left, 132, 688, 456, false})
		} else {
			s = append(s, surface{left, 132, 688, 370, false}, surface{left, 516, 688, 72, false})
			if d.part == 0 {
				s = append(s, surface{220, 414, 640, 40, true})
			}
		}
	case 2:
		if d.clipMain && d.clipLarge {
			s = append(s, surface{left, 76, 688, 512, false})
		} else if d.clipMain {
			s = append(s, surface{left, 76, 268, 512, true}, surface{476, 76, 408, 512, false})
			if d.clipTrim {
				s = append(s, surface{600, 444, 72, 34, true}, surface{796, 444, 72, 34, true})
			}
			if d.clipMore {
				s = append(s, surface{492, 444, 270, 34, true})
			}
		} else {
			s = append(s, surface{left, 76, 688, 200, false})
		}
	case 3:
		s = append(s, surface{left, 76, 268, 512, true}, surface{476, 76, 408, 512, false})
	case pickPage:
		s = append(s, surface{left, 76, 688, 104, false}, surface{left, 194, 688, 232, true}, surface{left, 440, 688, 148, false})
	}
	return s
}

func (d *desk) build() {
	d.controls = map[int]uintptr{}
	d.optional = map[uintptr]*bool{}
	d.muted = map[uintptr]bool{}
	d.buttons = map[uintptr]bool{}
	d.normal = typeface(d.px(16), 400)
	d.bold = typeface(d.px(16), 600)
	d.heading = typeface(d.px(26), 600)
	d.hero = typeface(d.px(54), 600)
	d.label(-1, 1, "Replay150", 28, 28, 140, 36, d.brand())
	for i, p := range pages {
		d.button(-1, 10+p.page, p.title, 22, 84+i*46, 148)
		if p.page < 4 {
			d.label(p.page, 0, p.title, left+4, 22, 180, 40, d.heading)
		}
	}
	d.caption(-1, 0, "Save replay", 30, 492, 130, 22)
	d.label(-1, 3, "", 30, 514, 130, 22, d.bold)
	d.caption(-1, 2, currentVersion, 30, 550, 130, 22)

	d.label(0, 30, "", 220, 94, 640, 24, d.bold)
	d.label(0, 31, "", 216, 122, 136, 68, d.hero)
	d.caption(0, 39, "", 354, 158, 480, 24)
	d.add(0, 32, "STATIC", "", 0xd, 220, 200, 640, 18, 0)
	d.button(0, 40, "Save replay", 220, 242, 260)
	d.button(0, 41, "Pause", 492, 242, 178)
	d.button(0, 43, "Test clip", 682, 242, 178)
	for i, row := range []struct {
		id   int
		name string
	}{{38, "Game"}, {33, "Quality"}, {37, "Audio"}, {35, "Last save"}} {
		d.caption(0, 0, row.name, 220, 338+i*34, 100, 24)
		d.label(0, row.id, "", 330, 338+i*34, 336, 24+i/3*20, 0) // Save errors can need two lines.
	}
	d.section(0, &d.hasLatest, func() {
		d.add(0, 45, "STATIC", "", 0x10d, 684, 338, 176, 99, 0)
		d.caption(0, 47, "", 684, 444, 176, 24)
		d.button(0, 46, "Watch", 684, 474, 176)
	})
	d.button(0, 44, "Show details", 220, 526, 150)
	d.section(0, &d.expanded, func() { d.caption(0, 34, "", 386, 524, 474, 46) })

	d.settingControls()
	d.galleryControls()
	d.profileControls()
	d.pickerControls()
	// The window's own buttons come last in the Tab order.
	for i, title := range []string{"Minimize", "Close"} {
		d.buttons[d.add(-1, 14+i, "BUTTON", title, 0x1000b, 804+i*42, 24, 38, 38, d.heading)] = true
	}
}

func (d *desk) combo(t, id, x, y, w int) uintptr {
	return d.add(t, id, "COMBOBOX", "", 0x210003, x, y, w, 290, d.normal)
}
func option(w uintptr, s string) {
	user.NewProc("SendMessageW").Call(w, 0x143, 0, uintptr(unsafe.Pointer(wide(s))))
}

func (d *desk) settingControls() {
	names := []string{"Resolution", "Frame rate", "Bitrate", "Replay length", "Audio bitrate", "Mouse cursor", "Encoder", "Codec", "Audio source", "Microphone", "Buffer limit", "Save notification", "Save shortcut", "Game shortcut", "Adaptive recording", "Save sound", "Picture shape"}
	field := func(i, slot, top int) {
		x, y := 220+slot%3*216, top+slot/3*72
		d.caption(1, 0, names[i], x+2, y, 200, 22)
		w := d.combo(1, 100+i, x, y+24, 208)
		for _, v := range nativeChoices(i) {
			option(w, nativeOption(i, v))
		}
	}
	for i, title := range settingParts {
		d.button(1, 180+i, title, left+6+i*169, 76, 169)
	}
	d.section(1, &d.parts[0], func() {
		for i, p := range qualityPresets {
			d.button(1, 160+i, p.name, 220+i*216, 150, 208)
		}
		d.caption(1, 164, "", 222, 198, 636, 24)
		for slot, i := range []int{3, 0, 1, 2, 16, 5} {
			field(i, slot, 238)
		}
		d.caption(1, 0, "Clips folder. Leave blank to use Videos.", 222, 388, 636, 22)
		d.edit(1, 120, "", 232, 423, 616)
	})
	d.section(1, &d.parts[1], func() {
		for slot, i := range []int{8, 9, 4, 12, 13, 15, 11} {
			field(i, slot, 150)
		}
		d.caption(1, 0, "Desktop audio records everything you hear, including calls.", 222, 386, 636, 24)
	})
	d.section(1, &d.parts[2], func() {
		for slot, i := range []int{6, 7, 10, 14} {
			field(i, slot, 150)
		}
		d.button(1, 124, "How adaptive works", 436, 246, 208)
		d.caption(1, 0, "Automatic settings suit most PCs. Change these only to fix a problem.", 222, 314, 636, 24)
	})
	d.section(1, &d.settingBar, func() {
		d.caption(1, 123, "", 220, 535, 400, 42)
		d.button(1, 122, "Discard", 632, 533, 108)
		d.button(1, 121, "Apply", 752, 533, 108)
	})
	d.section(1, &d.parts[3], func() {
		row := func(i int, title, text string, id int) {
			y := 148 + i*72
			d.label(1, 0, title, 220, y, 440, 24, d.bold)
			d.caption(1, id, text, 220, y+24, 440, 42)
		}
		row(0, "Battery saver", "Records at 30 FPS while on battery.", 0)
		d.button(1, 90, "", 804, 156, 56)
		row(1, "Start with Windows", "Keeps the recorder ready in the tray.", 0)
		d.button(1, 82, "", 804, 228, 56)
		row(2, "Check for updates daily", "Only tells you. Nothing installs by itself.", 0)
		d.button(1, 81, "", 804, 300, 56)
		row(3, "Replay150 "+currentVersion, "See if a newer version is ready.", 83)
		d.button(1, 80, "Check for updates", 676, 376, 184)
		row(4, "Automatic cleanup", "After a save, permanently deletes the oldest managed clips above the limit. Favorites stay.", 0)
		w := d.combo(1, 91, 676, 450, 184)
		for _, n := range storageLimits {
			option(w, limitName(n))
		}
		row(5, "Diagnostics", "Saves a local report without clips, game names or paths. Nothing is uploaded.", 0)
		d.button(1, 93, "Export report", 676, 520, 184)
	})
}
func limitName(gb int) string {
	if gb == 0 {
		return "Off"
	}
	return fmt.Sprintf("%d GB", gb)
}

func (d *desk) galleryControls() {
	d.section(2, &d.clipEmpty, func() {
		d.label(2, 167, "", 220, 100, 620, 28, d.bold)
		d.caption(2, 168, "", 220, 134, 620, 48)
		d.button(2, 166, "Open folder", 220, 206, 186)
	})
	d.section(2, &d.clipMain, func() {
		d.caption(2, 60, "", 286, 33, 170, 24)
		d.combo(2, 154, 632, 28, 160)
		// Fixed-height owner drawn rows retain standard keyboard navigation.
		d.section(2, &d.clipList, func() { d.add(2, 61, "LISTBOX", "", 0x200151, 204, 86, 252, 492, 0) })
		send(d.controls[61], 0x1a0, 0, uintptr(d.px(clipRow)))
		d.add(2, 140, "STATIC", "", 0x10d, 492, 92, 376, 212, 0)
		d.slider(2, 150, 490, 314, 288)
		send(d.controls[150], 0x417, 0, 50)  // Arrow keys move 5 s.
		send(d.controls[150], 0x415, 0, 100) // Page keys move 10 s.
		d.caption(2, 147, "", 786, 316, 84, 24)
		d.button(2, 62, "Play", 492, 348, 88)
		d.button(2, 141, "−5 s", 586, 348, 58)
		d.button(2, 142, "+5 s", 650, 348, 58)
		d.button(2, 145, "Mute", 714, 348, 72)
		d.slider(2, 153, 792, 354, 78)
		send(d.controls[153], 0x417, 0, 10)
		send(d.controls[153], 0x415, 0, 20)
		send(d.controls[153], 0x405, 1, 80)
		d.section(2, &d.clipList, func() {
			d.button(2, 157, "Favorite", 492, 396, 100)
			d.button(2, 159, "Trim", 600, 396, 82)
			d.button(2, 165, "More", 690, 396, 82)
		})
		d.button(2, 149, "Enlarge", 780, 396, 88)
		d.caption(2, 68, "", 492, 534, 376, 44)
	})
	// Only clips with a separate microphone track need this choice.
	d.section(2, &d.clipTrack, func() { d.button(2, 146, "Audio", 476, 24, 148) })
	d.section(2, &d.clipTrim, func() {
		d.button(2, 151, "Set start", 492, 442, 100)
		d.edit(2, 65, "0", 608, 452, 56)
		d.button(2, 152, "Set end", 688, 442, 100)
		d.edit(2, 66, "", 804, 452, 56)
		d.button(2, 67, "Save trimmed copy", 492, 488, 376)
	})
	d.section(2, &d.clipMore, func() {
		d.edit(2, 155, "", 502, 452, 250)
		send(d.controls[155], 0xc5, 80, 0)
		d.button(2, 156, "Rename", 772, 442, 96)
		d.button(2, 148, "Other player", 492, 488, 130)
		d.button(2, 64, "Open folder", 630, 488, 130)
		d.button(2, 158, "Delete", 768, 488, 100)
	})
}

func (d *desk) profileControls() {
	d.button(3, 78, "Add game", 632, 24, 160)
	d.add(3, 71, "LISTBOX", "", 0x200151, 204, 86, 252, 492, 0)
	send(d.controls[71], 0x1a0, 0, uintptr(d.px(42)))
	d.label(3, 74, "", 496, 92, 368, 26, d.bold)
	d.caption(3, 70, "", 496, 120, 368, 46)
	for i, name := range []string{"Resolution", "Frame rate", "Bitrate", "Encoder", "Codec"} {
		d.caption(3, 0, name, 496, 185+i*42, 110, 24)
		d.combo(3, 130+i, 612, 178+i*42, 252)
	}
	d.button(3, 75, "Save changes", 496, 400, 180)
	d.button(3, 76, "Use defaults", 684, 400, 180)
	d.button(3, 72, "Remove game", 496, 446, 180)
	d.caption(3, 77, "", 496, 498, 368, 76)
}

func (d *desk) pickerControls() {
	d.label(pickPage, 170, "", left+4, 22, 405, 40, d.heading)
	d.label(pickPage, 172, "", 220, 94, 640, 72, 0)
	d.add(pickPage, 171, "LISTBOX", "", 0x200151, 206, 204, 668, 212, 0)
	send(d.controls[171], 0x1a0, 0, uintptr(d.px(34)))
	d.button(pickPage, 173, "Add game", 220, 456, 200)
	d.section(pickPage, &d.canCancel, func() { d.button(pickPage, 174, "Back to Games", 432, 456, 200) })
	d.caption(pickPage, 176, "", 220, 508, 640, 24)
	d.caption(pickPage, 175, "", 220, 534, 640, 44)
}
