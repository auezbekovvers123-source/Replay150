package main

import "math"

// Software glass. Everything here runs once when a page or a control changes,
// so nothing is blurred, blended or animated while a game is running.

// picture holds top-down BGRA pixels placed at x, y inside a window.
type picture struct {
	x, y, w, h int
	pix        []byte
}

func newPicture(x, y, w, h int) *picture {
	return &picture{x, y, w, h, make([]byte, w*h*4)}
}

// at clamps to the edge, so refraction near a border never reads outside.
func (p *picture) at(x, y int) []byte {
	x, y = min(max(x-p.x, 0), p.w-1), min(max(y-p.y, 0), p.h-1)
	i := (y*p.w + x) * 4
	return p.pix[i : i+4 : i+4]
}

// crop copies one area, which may extend past the source.
func (p *picture) crop(x, y, w, h int) *picture {
	out := newPicture(x, y, w, h)
	if x >= p.x && y >= p.y && x+w <= p.x+p.w && y+h <= p.y+p.h {
		for row := 0; row < h; row++ {
			from := ((y-p.y+row)*p.w + x - p.x) * 4
			copy(out.pix[row*w*4:(row+1)*w*4], p.pix[from:])
		}
		return out
	}
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			copy(out.pix[(row*w+col)*4:], p.at(x+col, y+row))
		}
	}
	return out
}

// backdrop is the light behind the glass: dark, with a few soft pools of color.
func backdrop(w, h int) *picture {
	p := newPicture(0, 0, w, h)
	type pool struct{ x, y, size, r, g, b float32 }
	pools := []pool{
		{0.02, 0.10, 0.42, 26, 104, 92},
		{0.20, 0.98, 0.40, 22, 62, 118},
		{0.62, 0.02, 0.34, 20, 58, 104},
		{1.00, 0.55, 0.42, 18, 88, 84},
		{0.60, 1.05, 0.30, 60, 52, 88},
	}
	// Color varies slowly: evaluate a coarse grid and interpolate.
	const step = 8
	cols, rows := w/step+2, h/step+2
	grid := make([][3]float32, cols*rows)
	for j := 0; j < rows; j++ {
		for i := 0; i < cols; i++ {
			c := [3]float32{12, 16, 20}
			u, v := float32(i*step)/float32(w), float32(j*step)/float32(w)
			tall := float32(h) / float32(w)
			for _, q := range pools {
				dx, dy := u-q.x, v-q.y*tall
				k := 0.68 * float32(math.Exp(float64(-(dx*dx+dy*dy)/(q.size*q.size*0.32))))
				c[0] += q.r * k
				c[1] += q.g * k
				c[2] += q.b * k
			}
			grid[j*cols+i] = c
		}
	}
	seed := uint32(2463534242)
	for y := 0; y < h; y++ {
		gy, fy := y/step, float32(y%step)/step
		for x := 0; x < w; x++ {
			gx, fx := x/step, float32(x%step)/step
			a, b := &grid[gy*cols+gx], &grid[gy*cols+gx+1]
			c, d := &grid[(gy+1)*cols+gx], &grid[(gy+1)*cols+gx+1]
			// A little noise hides the steps an 8-bit gradient would show.
			seed ^= seed << 13
			seed ^= seed >> 17
			seed ^= seed << 5
			noise := float32(seed&255) / 255
			i := (y*w + x) * 4
			for k := 0; k < 3; k++ {
				top, low := a[k]+(b[k]-a[k])*fx, c[k]+(d[k]-c[k])*fx
				p.pix[i+2-k] = byte(top + (low-top)*fy + noise)
			}
			p.pix[i+3] = 255
		}
	}
	return p
}

// glass describes one pane. Colors are 0xBBGGRR like the rest of the window.
type glass struct {
	radius, bevel, bend float32 // Corner, width of the curved edge, and how far it bends light.
	tint                uint32
	fill                float32 // Tint strength, 1 is opaque.
	rim                 float32 // Edge highlight strength.
	shadow              float32 // Width of the soft shadow outside the pane.
	glow                float32 // Brightness of the thick edge.
}

// pane draws glass over dst, looking through to src. Both use window coordinates.
func (g glass) pane(dst, src *picture, x, y, w, h int) {
	halfW, halfH := float32(w)/2, float32(h)/2
	r := min(g.radius, halfW, halfH)
	cx, cy := float32(x)+halfW, float32(y)+halfH
	tr, tg, tb := float32(g.tint&255), float32(g.tint>>8&255), float32(g.tint>>16&255)
	reach := int(g.shadow)
	bevel := max(g.bevel, 1)
	for py := max(y-reach, dst.y); py < min(y+h+reach, dst.y+dst.h); py++ {
		dy := float32(py) + 0.5 - cy
		ay := max(dy, -dy) - (halfH - r)
		for px := max(x-reach, dst.x); px < min(x+w+reach, dst.x+dst.w); px++ {
			dx := float32(px) + 0.5 - cx
			ax := max(dx, -dx) - (halfW - r)
			// Signed distance to the rounded edge, and the direction it faces.
			var dist, nx, ny float32
			if ax > 0 && ay > 0 {
				l := float32(math.Sqrt(float64(ax*ax + ay*ay)))
				dist, nx, ny = l-r, ax/l, ay/l
			} else if ax > ay {
				dist, nx = ax-r, 1
			} else {
				dist, ny = ay-r, 1
			}
			if dx < 0 {
				nx = -nx
			}
			if dy < 0 {
				ny = -ny
			}
			out := dst.pix[((py-dst.y)*dst.w+px-dst.x)*4:]
			out = out[:4:4]
			cover := min(max(0.5-dist, 0), 1)
			if cover < 1 && g.shadow > 0 {
				k := 1 - max(dist, 0)/g.shadow
				if k > 0 {
					dark := 1 - 0.30*k*k
					for i := range out[:3] {
						out[i] = byte(float32(out[i]) * dark)
					}
				}
			}
			if cover == 0 {
				continue
			}
			var red, green, blue float32
			depth := -dist
			if g.fill < 1 && g.bend != 0 && depth < bevel {
				// The curved edge pulls light in from further away, and splits it a little.
				k := 1 - max(depth, 0)/bevel
				push := g.bend * k * k
				look := func(scale float32) []byte {
					return src.at(px-int(nx*push*scale), py-int(ny*push*scale))
				}
				red, green, blue = float32(look(1.12)[2]), float32(look(1)[1]), float32(look(0.88)[0])
			} else {
				s := src.at(px, py)
				red, green, blue = float32(s[2]), float32(s[1]), float32(s[0])
			}
			red += (tr - red) * g.fill
			green += (tg - green) * g.fill
			blue += (tb - blue) * g.fill
			if g.glow > 0 && depth < bevel {
				// Light gathers in the thick edge, mostly on the side facing it.
				k := 1 - max(depth, 0)/bevel
				lit := g.glow * k * k * (0.45 + 0.55*max(-(nx*0.55+ny*0.83), 0))
				red += (255 - red) * lit
				green += (255 - green) * lit
				blue += (255 - blue) * lit
			}
			if g.rim > 0 && depth < 2.5 {
				// Light from the top left, with a weaker return on the far side.
				facing := -(nx*0.55 + ny*0.83)
				shine := float32(0.16)
				if facing > 0 {
					shine += 0.60 * facing * facing
				} else {
					shine += 0.28 * facing * facing
				}
				line := max(0, 1-max(depth-0.5, 0)/2)
				shine *= g.rim * line * line
				red += (255 - red) * shine
				green += (255 - green) * shine
				blue += (255 - blue) * shine
			}
			out[2] = byte(float32(out[2]) + (red-float32(out[2]))*cover)
			out[1] = byte(float32(out[1]) + (green-float32(out[1]))*cover)
			out[0] = byte(float32(out[0]) + (blue-float32(out[0]))*cover)
		}
	}
}

// contrast is the WCAG ratio between a text color and one background pixel.
func contrast(color uint32, bgra []byte) float64 {
	light := func(r, g, b float64) float64 {
		f := func(v float64) float64 {
			if v /= 255; v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+0.055)/1.055, 2.4)
		}
		return 0.2126*f(r) + 0.7152*f(g) + 0.0722*f(b)
	}
	a := light(float64(color&255), float64(color>>8&255), float64(color>>16&255))
	b := light(float64(bgra[2]), float64(bgra[1]), float64(bgra[0]))
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

const (
	textColor  = 0xf7f5f3
	mutedColor = 0xccc3ba
	mint       = 0xbcebc2
	inkColor   = 0x1c1712 // Text on mint.
	wellColor  = 0x1a1510 // Lists and text fields: content, not glass.
	fieldColor = wellColor
	chosenRow  = 0x4a3f2e
	offColor   = 0x958b82
)

// Surfaces, at 96 DPI. Glass is for navigation and controls. Content sits in wells.
var (
	cardGlass    = glass{radius: 22, bevel: 16, bend: 46, tint: 0x2a221a, fill: 0.42, rim: 0.85, shadow: 14, glow: 0.13}
	wellGlass    = glass{radius: 14, bevel: 1, tint: wellColor, fill: 1, rim: 0.22}
	buttonGlass  = glass{radius: 20, bevel: 11, bend: 22, tint: 0xffffff, fill: 0.09, rim: 1, glow: 0.22}
	hoverGlass   = glass{radius: 20, bevel: 11, bend: 22, tint: 0xffffff, fill: 0.17, rim: 1.15, glow: 0.22}
	pressedGlass = glass{radius: 20, bevel: 11, bend: 10, tint: 0x000000, fill: 0.30, rim: 0.6}
	quietGlass   = glass{radius: 20, bevel: 11, bend: 10, tint: 0xffffff, fill: 0.03, rim: 0.3}
	mintGlass    = glass{radius: 20, bevel: 11, bend: 22, tint: mint, fill: 0.90, rim: 1}
	mintHotGlass = glass{radius: 20, bevel: 11, bend: 22, tint: 0xd4f7d9, fill: 0.96, rim: 1}
	chosenGlass  = glass{radius: 20, bevel: 11, bend: 22, tint: mint, fill: 0.20, rim: 1.1, glow: 0.22}
	fieldGlass   = glass{radius: 10, bevel: 1, tint: wellColor, fill: 0.80, rim: 0.7}
)

// scaled converts a surface to the display scale.
func (g glass) scaled(dpi int) glass {
	k := float32(dpi) / 96
	g.radius, g.bevel, g.bend, g.shadow = g.radius*k, g.bevel*k, g.bend*k, g.shadow*k
	return g
}
