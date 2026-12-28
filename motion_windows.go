package main

import (
	"math"
	"time"
	"unsafe"
)

// Small, short movements. The timer runs only while something moves, and never
// when Windows has animations turned off.

const motionTimer = 3

type motion struct {
	heat   map[uintptr]float64 // Hover, 0 to 1, per button.
	knob   map[uintptr]float64 // Switch position, 0 off to 1 on.
	saved  time.Time           // When the last save was noticed.
	moving bool
	still  bool
}

func (d *desk) setUpMotion() {
	d.motion.heat, d.motion.knob = map[uintptr]float64{}, map[uintptr]float64{}
	on := int32(1)
	win("SystemParametersInfoW", 0x1042, 0, uintptr(unsafe.Pointer(&on)), 0) // SPI_GETCLIENTAREAANIMATION
	d.motion.still = on == 0
}
func (d *desk) move() {
	if !d.motion.moving {
		d.motion.moving = true
		win("SetTimer", d.w, motionTimer, 15, 0)
	}
}

// approach moves toward a goal quickly at first, then settles.
func approach(at, goal float64) float64 {
	if at += (goal - at) * 0.3; math.Abs(goal-at) < 0.03 {
		return goal
	}
	return at
}
func (d *desk) switchOn(id uint32) bool {
	c := d.current.Config
	return id == 90 && c.BatterySaver || id == 81 && c.Updates || id == 82 && d.current.Startup
}

const savedShow = 2500 * time.Millisecond

func (d *desk) justSaved() bool { return time.Since(d.motion.saved) < savedShow }

// step advances every movement and stops the timer once all have settled.
func (d *desk) step() {
	m := &d.motion
	busy := false
	for w, at := range m.heat {
		goal := 0.0
		if w == d.hot {
			goal = 1
		}
		if at == goal {
			if goal == 0 {
				delete(m.heat, w)
			}
			continue
		}
		m.heat[w] = approach(at, goal)
		busy = true
		win("InvalidateRect", w, 0, 0)
	}
	for _, id := range []uint32{81, 82, 90} {
		w, goal := d.controls[int(id)], 0.0
		if d.switchOn(id) {
			goal = 1
		}
		if at, seen := m.knob[w]; seen && at != goal {
			m.knob[w] = approach(at, goal)
			busy = true
			win("InvalidateRect", w, 0, 0)
		}
	}
	if d.justSaved() {
		busy = true
		if d.tab == 0 {
			win("InvalidateRect", d.controls[32], 0, 0)
		}
	}
	if !busy {
		m.moving = false
		win("KillTimer", d.w, motionTimer)
		if !m.saved.IsZero() {
			m.saved = time.Time{}
			d.refresh()
			win("InvalidateRect", d.controls[32], 0, 0)
		}
	}
}

// blend mixes two surfaces, for the way in and out of a hover.
func blend(a, b glass, t float64) glass {
	k := float32(t)
	mix := func(x, y float32) float32 { return x + (y-x)*k }
	b.fill, b.rim, b.bend, b.glow = mix(a.fill, b.fill), mix(a.rim, b.rim), mix(a.bend, b.bend), mix(a.glow, b.glow)
	tint := uint32(0)
	for shift := 0; shift < 24; shift += 8 {
		tint |= uint32(mix(float32(a.tint>>shift&255), float32(b.tint>>shift&255))) << shift
	}
	b.tint = tint
	return b
}
