package main

import "math"

// The window has no Windows frame. Its rounded corners and shadow are pixels, so
// they can match the shapes inside it.

const (
	sideInset  = 10
	sideRound  = 16
	windowEdge = sideRound + sideInset // Corners share a center with the sidebar's.
	shadowSize = 44
	shadowDown = 12
)

// roundCorner is how much of a pixel at a distance from both edges lies inside.
func roundCorner(x, y, r float32) float32 {
	dx, dy := r-x-0.5, r-y-0.5
	if dx <= 0 || dy <= 0 {
		return 1
	}
	return min(max(r-float32(math.Hypot(float64(dx), float64(dy)))+0.5, 0), 1)
}

// present copies a drawn area to the window's own pixels and cuts the corners.
func (p *picture) present(to []byte, d area, r float32) {
	for y := d.y0; y < d.y1; y++ {
		row := to[y*p.w*4 : (y+1)*p.w*4]
		copy(row[d.x0*4:d.x1*4], p.pix[(y*p.w+d.x0)*4:])
		fromEdge := min(y, p.h-1-y)
		if float32(fromEdge) >= r {
			continue
		}
		cut := func(x int) {
			if k := roundCorner(float32(min(x, p.w-1-x)), float32(fromEdge), r); k < 1 {
				for i := x * 4; i < x*4+4; i++ {
					row[i] = byte(float32(row[i])*k + 0.5)
				}
			}
		}
		n := int(math.Ceil(float64(r)))
		for x := d.x0; x < min(d.x1, n); x++ {
			cut(x)
		}
		for x := max(d.x0, p.w-n, n); x < d.x1; x++ {
			cut(x)
		}
	}
}

// castShadow fills the pixels around a window of w by h, m wide on every side.
func castShadow(to []byte, w, h, m int, r, down, strong float32) {
	full, tall := w+2*m, h+2*m
	soft := float32(m) - down
	n := min(m+int(r)+1, full/2) // Past the corner a row does not change.
	last := -1
	for y := 0; y < tall; y++ {
		row := to[y*full*4 : (y+1)*full*4]
		flat := y > m+int(r+down)+1 && y < m+h-int(r)-1
		if flat && last >= 0 {
			copy(row, to[last*full*4:(last+1)*full*4])
			continue
		}
		shade := func(x int) byte {
			px, py := float32(x-m)+0.5, float32(y-m)+0.5-down
			dx := max(r-px, 0)
			dy := max(r-py, py-(float32(h)-r), 0)
			d := float32(math.Hypot(float64(dx), float64(dy))) - r
			k := 1 - (d+soft*0.25)/(soft*1.25) // It starts a little inside the edge.
			if k <= 0 {
				return 0
			}
			k = min(k, 1)
			k = 255 * strong * k * k * k
			if ix, iy := min(x-m, m+w-1-x), min(y-m, m+h-1-y); ix >= 0 && iy >= 0 {
				k *= 1 - roundCorner(float32(ix), float32(iy), r) // Never over the window itself.
			}
			return byte(k)
		}
		for x := 0; x < n; x++ {
			a := shade(x)
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = 0, 0, 0, a
			o := (full - 1 - x) * 4
			row[o], row[o+1], row[o+2], row[o+3] = 0, 0, 0, a
		}
		a := shade(n)
		for x := n; x < full-n; x++ {
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = 0, 0, 0, a
		}
		if flat {
			last = y
		}
	}
}
