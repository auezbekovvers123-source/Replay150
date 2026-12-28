package main

import (
	"fmt"
	"unsafe"
)

func (d *desk) loadProfile() {
	name := d.selected(71, d.games)
	d.profileBase = d.current.Profiles[name]
	d.profileGlobal = d.current.Config
	global := nativeFields(&d.profileGlobal)
	d.profileName, d.profileDirty = name, false
	d.text(74, gameLabel(name))
	d.enable(name != "", 72, 75, 130, 131, 132, 133, 134)
	d.enable(d.profileBase != (videoProfile{}), 76)
	if name == "" {
		d.text(74, "No games yet")
	}
	d.loading = true
	defer func() { d.loading = false }()
	for i, field := range profileFields {
		w := d.controls[130+i]
		send(w, 0x14b, 0, 0)
		add := func(s string) { user.NewProc("SendMessageW").Call(w, 0x143, 0, uintptr(unsafe.Pointer(wide(s)))) }
		add("Default · " + nativeOption(field, *global[field]))
		selected := 0
		for j, v := range nativeChoices(field) {
			add(nativeOption(field, v))
			if d.profileBase[i].Set && d.profileBase[i].Value == v {
				selected = j + 1
			}
		}
		send(w, 0x14e, uintptr(selected), 0)
	}
	d.text(77, "Default follows Settings. Change a value here to use it for this game only.")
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
	if !d.dialog(fmt.Sprintf("Change video settings for %s? This clears any replay buffered for this game.", gameLabel(name)), 0x124) {
		return
	}
	d.sync(panelRequest{Action: "profile", Name: name, Base: d.profileGlobal, ProfileBase: d.profileBase, ProfileNext: p})
	if d.current.Error == "" {
		d.gameList()
		d.text(77, "Saved for "+gameLabel(name)+".")
	}
}
