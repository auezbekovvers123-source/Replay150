package main

import (
	"fmt"
	"path/filepath"
	"unsafe"
)

func (d *desk) profileControls() {
	d.caption(3, 70, "", 218, 78, 620, 46)
	d.add(3, 71, "LISTBOX", "", 0x210151, 218, 130, 620, 116, 0)
	send(d.controls[71], 0x1a0, 0, uintptr(d.px(30)))
	d.label(3, 74, "", 218, 256, 625, 27, d.bold)
	d.button(3, 78, "Add game", 630, 24, 208)
	for i, label := range []string{"Resolution", "Frame rate", "Video bitrate", "Encoder", "Codec"} {
		x, y := 218+i%3*212, 292+i/3*66
		d.caption(3, 0, label, x, y, 200, 21)
		d.add(3, 130+i, "COMBOBOX", "", 0x210003, x, y+22, 200, 248, d.normal)
	}
	d.button(3, 75, "Save profile", 642, 377, 198)
	d.button(3, 76, "Use global settings", 218, 431, 200)
	d.button(3, 73, "Reload", 430, 431, 200)
	d.button(3, 72, "Remove game", 642, 431, 198)
	d.caption(3, 77, "", 218, 490, 620, 68)
}
func (d *desk) loadProfile() {
	name := d.selected(71, d.games)
	d.profileBase = d.current.Profiles[name]
	d.profileGlobal = d.current.Config
	global := nativeFields(&d.profileGlobal)
	d.text(74, "Video settings    /    "+gameLabel(name))
	d.enable(name != "", 72, 75, 130, 131, 132, 133, 134)
	d.enable(d.profileBase != (videoProfile{}), 76)
	if name == "" {
		d.text(74, "Add a game to give it its own video settings")
	}
	d.loading = true
	defer func() { d.loading = false }()
	for i, field := range profileFields {
		w := d.controls[130+i]
		send(w, 0x14b, 0, 0)
		add := func(s string) { user.NewProc("SendMessageW").Call(w, 0x143, 0, uintptr(unsafe.Pointer(wide(s)))) }
		add("Global · " + nativeOption(field, *global[field]))
		selected := 0
		for j, v := range nativeChoices(field) {
			add(nativeOption(field, v))
			if d.profileBase[i].Set && d.profileBase[i].Value == v {
				selected = j + 1
			}
		}
		send(w, 0x14e, uintptr(selected), 0)
	}
	d.text(77, name+"\r\nGlobal values follow Recording settings. Audio and privacy apply to every game.")
}
func (d *desk) saveProfile(reset bool) {
	name := d.selected(71, d.games)
	if name == "" {
		d.dialog("Register and select a game first.", 48)
		return
	}
	var p videoProfile
	if !reset {
		for i, field := range profileFields {
			idx := int(send(d.controls[130+i], 0x147, 0, 0))
			vals := nativeChoices(field)
			if idx < 0 || idx > len(vals) {
				return
			}
			if idx > 0 {
				p[i] = override{true, vals[idx-1]}
			}
		}
	}
	if p == d.profileBase {
		d.loadProfile()
		return
	}
	if !d.dialog(fmt.Sprintf("Apply video settings to %s? This clears any replay buffered for this game.", filepath.Base(name)), 0x124) {
		return
	}
	d.sync(panelRequest{Action: "profile", Name: name, Base: d.profileGlobal, ProfileBase: d.profileBase, ProfileNext: p})
	if d.current.Error == "" {
		d.gameList()
		d.text(77, "Profile saved for "+filepath.Base(name))
	}
}
