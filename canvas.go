package main

import (
	"encoding/binary"
	"math"
	"runtime"
	"sync"
)

// The window is drawn in software from a list of shapes. Each frame builds the
// whole list, compares it with the last one and repaints only what changed, so
// an idle window costs nothing and an animation costs only its own area.

// ink is a color, 0xRRGGBBAA.
type ink uint32

func (c ink) fade(k float32) ink {
	return c&^255 | ink(float32(c&255)*min(max(k, 0), 1)+0.5)
}
func mixInk(a, b ink, t float32) ink {
	t = min(max(t, 0), 1)
	var out ink
	for s := 0; s < 32; s += 8 {
		x, y := float32(a>>s&255), float32(b>>s&255)
		out |= ink(x+(y-x)*t+0.5) << s
	}
	return out
}

// picture holds top-down BGRA pixels.
type picture struct {
	w, h int
	pix  []byte
	soft bool // The alpha channel counts, and colors are already multiplied by it.
}

func newPicture(w, h int) *picture {
	p := &picture{w: w, h: h, pix: make([]byte, w*h*4)}
	for i := 3; i < len(p.pix); i += 4 {
		p.pix[i] = 255 // Windows can treat anything else as see-through.
	}
	return p
}

// mask holds the coverage of one glyph or icon.
type mask struct {
	x, y, w, h int // Offset from the drawing position.
	a          []byte
}

type area struct{ x0, y0, x1, y1 int }

func (a area) empty() bool { return a.x1 <= a.x0 || a.y1 <= a.y0 }
func (a area) cut(b area) area {
	return area{max(a.x0, b.x0), max(a.y0, b.y0), min(a.x1, b.x1), min(a.y1, b.y1)}
}
func (a area) join(b area) area {
	if a.empty() {
		return b
	}
	if b.empty() {
		return a
	}
	return area{min(a.x0, b.x0), min(a.y0, b.y0), max(a.x1, b.x1), max(a.y1, b.y1)}
}
func (a area) size() int { return max(a.x1-a.x0, 0) * max(a.y1-a.y0, 0) }

type shape uint8

const (
	fillShape shape = iota
	lineShape
	shadowShape
	ringShape
	maskShape
	imageShape
	frostShape
)

// op is one shape in device pixels. It is comparable, which is how frames are compared.
type op struct {
	kind       shape
	box        area // Every pixel it can touch.
	x, y, w, h float32
	r          float32 // Corner radius.
	s          float32 // Line width, shadow size, ring width or blur.
	from, to   ink     // Top and bottom color.
	a0, a1     float32 // Ring angles in turns.
	mask       *mask
	pic        *picture
	gen        int // Changes when a picture's pixels do.
}

type canvas struct {
	*picture
	shown []op
}

// changed lists the areas that differ between two frames.
func changed(old, next []op, all area) []area {
	before := next                                           // Everything drawn, for the frosted shapes below.
	for len(old) > 0 && len(next) > 0 && old[0] == next[0] { // Most of a window stays as it was.
		old, next = old[1:], next[1:]
	}
	for len(old) > 0 && len(next) > 0 && old[len(old)-1] == next[len(next)-1] {
		old, next = old[:len(old)-1], next[:len(next)-1]
	}
	if len(old) == 0 && len(next) == 0 {
		return nil
	}
	count := make(map[op]int, len(old))
	for _, o := range old {
		count[o]++
	}
	var out []area
	mark := func(b area) {
		b = b.cut(all)
		if b.empty() {
			return
		}
		for again := true; again; { // Merge areas that touch or nearly fill their union.
			again = false
			for i, a := range out {
				if u := a.join(b); u.size() <= (a.size()+b.size())*5/4 {
					b = u
					out = append(out[:i], out[i+1:]...)
					again = true
					break
				}
			}
		}
		out = append(out, b)
	}
	for _, o := range next {
		if count[o] > 0 {
			count[o]--
		} else {
			mark(o.box)
		}
	}
	for o, n := range count {
		if n > 0 {
			mark(o.box)
		}
	}
	// Frosted shapes read what is behind them, so they repaint as a whole.
	for again := true; again; {
		again = false
		for _, o := range before {
			if o.kind != frostShape {
				continue
			}
			for i, a := range out {
				if !a.cut(o.box).empty() && a.join(o.box) != a {
					out[i] = a.join(o.box)
					again = true
				}
			}
		}
	}
	for i := 0; i < len(out); i++ { // Growing can make areas overlap again.
		for j := i + 1; j < len(out); j++ {
			if !out[i].cut(out[j]).empty() {
				out[i] = out[i].join(out[j])
				out = append(out[:j], out[j+1:]...)
				i, j = -1, len(out)
			}
		}
	}
	return out
}

// draw shows the next frame and returns the areas it repainted.
func (c *canvas) draw(next []op) []area {
	all := area{0, 0, c.w, c.h}
	dirty := []area{all}
	if c.shown != nil {
		dirty = changed(c.shown, next, all)
	}
	for _, d := range dirty {
		c.paint(next, d)
	}
	c.shown = append(c.shown[:0], next...)
	return dirty
}

var painters = min(max(runtime.NumCPU()/2, 1), 4) // Leave cores for the game.

func (c *canvas) paint(ops []op, d area) {
	for len(ops) > 0 {
		n := 0
		for n < len(ops) && ops[n].kind != frostShape {
			n++
		}
		c.bands(ops[:n], d)
		if n < len(ops) {
			ops[n].paintFrost(c.picture, d)
			n++
		}
		ops = ops[n:]
	}
}

// bands paints in horizontal strips that never share a pixel.
func (c *canvas) bands(ops []op, d area) {
	n := painters
	if d.size() < 60000 {
		n = 1
	}
	inBands(n, func(i int) {
		strip := area{d.x0, d.y0 + (d.y1-d.y0)*i/n, d.x1, d.y0 + (d.y1-d.y0)*(i+1)/n}
		for k := range ops {
			if b := ops[k].box.cut(strip); !b.empty() {
				ops[k].paint(c.picture, b)
			}
		}
	})
}

func (o *op) paint(p *picture, b area) {
	switch o.kind {
	case fillShape:
		o.paintFill(p, b)
	case lineShape:
		o.paintLine(p, b)
	case shadowShape:
		o.paintShadow(p, b)
	case ringShape:
		o.paintRing(p, b)
	case maskShape:
		o.paintMask(p, b)
	case imageShape:
		o.paintImage(p, b)
	}
}

// blend mixes one color into one pixel. a is 0 to 255.
func blend(q []byte, r, g, b, a int) {
	mixOf(r, g, b, a).one(q)
}

// tint is a color prepared for mixing into many pixels. The channels sit in
// 16-bit lanes of one number, so a pixel or two take a single multiplication.
type tint struct{ even, odd, keep uint64 }

const lanes, half = 0x00ff00ff00ff00ff, 0x0080008000800080

func mixOf(r, g, b, a int) tint {
	even := uint64(b) | uint64(r)<<16
	odd := uint64(g) | 255<<16 // The window stays opaque.
	return tint{(even|even<<32)*uint64(a) + half, (odd|odd<<32)*uint64(a) + half, uint64(255 - a)}
}
func (t tint) mix(p uint64) uint64 {
	even, odd := p&lanes*t.keep+t.even, p>>8&lanes*t.keep+t.odd
	even = (even + even>>8&lanes) >> 8 & lanes // Divides every lane by 255, rounded.
	odd = (odd + odd>>8&lanes) & (lanes << 8)
	return even | odd
}
func (t tint) one(q []byte) {
	binary.LittleEndian.PutUint32(q, uint32(t.mix(uint64(binary.LittleEndian.Uint32(q)))))
}

// all mixes the color into a row of pixels.
func (t tint) all(row []byte) {
	for len(row) >= 8 {
		binary.LittleEndian.PutUint64(row, t.mix(binary.LittleEndian.Uint64(row)))
		row = row[8:]
	}
	if len(row) >= 4 {
		t.one(row)
	}
}

// cross mixes one row of pixels into another.
func cross(row, from []byte, a int) {
	k, keep := uint64(a), uint64(255-a)
	for i := 0; i+4 <= len(row); i += 4 {
		p, q := uint64(binary.LittleEndian.Uint32(row[i:])), uint64(binary.LittleEndian.Uint32(from[i:]))|255<<24
		even, odd := p&lanes*keep+q&lanes*k+half, p>>8&lanes*keep+q>>8&lanes*k+half
		even = (even + even>>8&lanes) >> 8 & lanes
		odd = (odd + odd>>8&lanes) & (lanes << 8)
		binary.LittleEndian.PutUint32(row[i:], uint32(even|odd))
	}
}

// flood fills a row with one opaque color.
func flood(row []byte, r, g, b int) {
	if len(row) < 4 {
		return
	}
	row[0], row[1], row[2], row[3] = byte(b), byte(g), byte(r), 255
	for n := 4; n < len(row); n *= 2 {
		copy(row[n:], row[:n])
	}
}

// tone is the color for one row.
func (o *op) tone(y int) (r, g, b, a int) {
	c := o.from
	if o.to != o.from {
		c = mixInk(o.from, o.to, (float32(y)+0.5-o.y)/o.h)
	}
	return int(c >> 24), int(c >> 16 & 255), int(c >> 8 & 255), int(c & 255)
}

// corner measures the distance to a rounded edge. Shapes that are not capsules
// get continuous corners: the curve starts earlier and has no visible join.
type corner struct {
	r      float32
	smooth bool
}

func cornerOf(w, h, r float32) corner {
	short := min(w, h) / 2
	r = min(r, short)
	if r*1.28 <= short {
		return corner{r * 1.28, true}
	}
	return corner{r, false}
}
func (c corner) dist(x, y float32) float32 {
	if x <= 0 {
		return y - c.r
	}
	if y <= 0 {
		return x - c.r
	}
	if !c.smooth {
		return float32(math.Sqrt(float64(x*x+y*y))) - c.r
	}
	if x < y {
		x, y = y, x
	}
	at := y / x * float32(len(bends)-2)
	i := int(at)
	return x*(bends[i]+(bends[i+1]-bends[i])*(at-float32(i))) - c.r
}

// bends holds the length of (1, t) for t from 0 to 1, measured so that equal
// lengths trace a continuous corner. Every other point is a multiple of these.
var bends = func() (out [514]float32) {
	const n = 2.5
	for i := range out {
		out[i] = float32(math.Pow(1+math.Pow(float64(i)/float64(len(out)-2), n), 1/n))
	}
	return
}()

// edge returns the coverage at a pixel for a shape inset by d.
type outline struct {
	cx, cy, hw, hh float32
	c              corner
}

func outlineOf(x, y, w, h, r float32) outline {
	return outline{x + w/2, y + h/2, w / 2, h / 2, cornerOf(w, h, r)}
}
func (o *outline) dist(px, py int) float32 {
	x, y := float32(px)+0.5-o.cx, float32(py)+0.5-o.cy
	return o.c.dist(max(x, -x)-(o.hw-o.c.r), max(y, -y)-(o.hh-o.c.r))
}

// solid returns the part of a row that is fully inside.
func (o *outline) solid(py int) (int, int) {
	y := float32(py) + 0.5 - o.cy
	y = max(y, -y)
	in := float32(1)
	if y > o.hh-1 {
		return 0, 0
	}
	if y > o.hh-o.c.r {
		in = o.c.r
	}
	return int(o.cx - o.hw + in + 1), int(o.cx + o.hw - in - 1)
}

// flat returns the columns between the corners.
func (o *outline) flat() (int, int) {
	return int(o.cx-o.hw+o.c.r) + 1, int(o.cx+o.hw-o.c.r) - 1
}

func (o *op) paintFill(p *picture, b area) {
	line := outlineOf(o.x, o.y, o.w, o.h, o.r)
	for y := b.y0; y < b.y1; y++ {
		r, g, bl, a := o.tone(y)
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		x0, x1 := line.solid(y)
		x0, x1 = max(x0, b.x0), min(x1, b.x1)
		soft := func(from, to int) {
			for x := from; x < to; x++ {
				if k := 0.5 - line.dist(x, y); k > 0 {
					blend(row[x*4:], r, g, bl, int(float32(a)*min(k, 1)+0.5))
				}
			}
		}
		if x1 <= x0 {
			soft(b.x0, b.x1)
			continue
		}
		soft(b.x0, x0)
		if a == 255 {
			flood(row[x0*4:x1*4], r, g, bl)
		} else if a > 0 {
			mixOf(r, g, bl, a).all(row[x0*4 : x1*4])
		}
		soft(x1, b.x1)
	}
}
func (o *op) paintLine(p *picture, b area) {
	line := outlineOf(o.x, o.y, o.w, o.h, o.r)
	for y := b.y0; y < b.y1; y++ {
		r, g, bl, a := o.tone(y)
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		draw := func(from, to int) {
			for x := from; x < to; x++ {
				d := line.dist(x, y)
				if k := min(0.5-d, 1) - min(max(0.5-d-o.s, 0), 1); k > 0 {
					blend(row[x*4:], r, g, bl, int(float32(a)*k+0.5))
				}
			}
		}
		edge := int(o.s) + 2
		if float32(y) > o.y+line.c.r+1 && float32(y) < o.y+o.h-line.c.r-2 && int(o.w) > 2*edge {
			draw(b.x0, min(b.x1, int(o.x)+edge))
			draw(max(b.x0, int(o.x+o.w)-edge), b.x1)
			continue
		}
		// Between the corners, only the rows along the edge itself have a line.
		left, right := line.flat()
		if d := line.dist(int(line.cx), y); right > left && (d < -o.s-0.5 || d > 0.5) {
			draw(b.x0, min(b.x1, left))
			draw(max(b.x0, right), b.x1)
		} else {
			draw(b.x0, b.x1)
		}
	}
}
func (o *op) paintShadow(p *picture, b area) {
	line := outlineOf(o.x, o.y, o.w, o.h, o.r)
	r, g, bl, a := int(o.from>>24), int(o.from>>16&255), int(o.from>>8&255), float32(o.from&255)
	above := line // The shape that casts it, which sits a little higher.
	above.cy -= o.a0
	flat0, flat1 := line.flat()
	for y := b.y0; y < b.y1; y++ {
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		x0, x1 := above.solid(y) // Covered by the shape itself.
		strength := func(x int) int {
			k := max(1-max(line.dist(x, y), 0)/o.s, 0)
			return int(a*k*k*k + 0.5)
		}
		soft := func(from, to int) {
			for x := max(from, b.x0); x < min(to, b.x1); x++ {
				if k := strength(x); k > 0 {
					blend(row[x*4:], r, g, bl, k)
				}
			}
		}
		if x1 > x0 {
			soft(b.x0, x0)
			soft(x1, b.x1)
			continue
		}
		// Between the corners a row has a single tone.
		left, right := max(flat0, b.x0), min(flat1, b.x1)
		if right <= left {
			soft(b.x0, b.x1)
			continue
		}
		soft(b.x0, left)
		if k := strength(left); k > 0 {
			mixOf(r, g, bl, k).all(row[left*4 : right*4])
		}
		soft(right, b.x1)
	}
}
func (o *op) paintRing(p *picture, b area) {
	cx, cy, half := o.x+o.w/2, o.y+o.h/2, o.s/2
	mid := o.w/2 - half
	end := func(turn float32) (float32, float32) {
		s, c := math.Sincos(float64(turn) * 2 * math.Pi)
		return cx + mid*float32(s), cy - mid*float32(c)
	}
	x0, y0 := end(o.a0)
	x1, y1 := end(o.a1)
	full := o.a1-o.a0 >= 0.9999
	for y := b.y0; y < b.y1; y++ {
		r, g, bl, a := o.tone(y)
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		for x := b.x0; x < b.x1; x++ {
			dx, dy := float32(x)+0.5-cx, float32(y)+0.5-cy
			l := float32(math.Sqrt(float64(dx*dx + dy*dy)))
			d := max(l-mid, mid-l) - half
			if d >= 0.5 {
				continue
			}
			if !full {
				turn := float32(math.Atan2(float64(dx), float64(-dy)) / (2 * math.Pi))
				if turn < 0 {
					turn++
				}
				if turn < o.a0 || turn > o.a1 {
					near := func(ex, ey float32) float32 {
						ex, ey = float32(x)+0.5-ex, float32(y)+0.5-ey
						return float32(math.Sqrt(float64(ex*ex+ey*ey))) - half
					}
					d = min(near(x0, y0), near(x1, y1))
				}
			}
			if k := 0.5 - d; k > 0 {
				blend(row[x*4:], r, g, bl, int(float32(a)*min(k, 1)+0.5))
			}
		}
	}
}
func (o *op) paintMask(p *picture, b area) {
	r, g, bl, a := int(o.from>>24), int(o.from>>16&255), int(o.from>>8&255), int(o.from&255)
	ox, oy := int(o.x)+o.mask.x, int(o.y)+o.mask.y
	for y := b.y0; y < b.y1; y++ {
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		from := o.mask.a[(y-oy)*o.mask.w:]
		for x := b.x0; x < b.x1; x++ {
			if k := int(from[x-ox]); k != 0 {
				blend(row[x*4:], r, g, bl, (k*a+127)/255)
			}
		}
	}
}
func (o *op) paintImage(p *picture, b area) {
	line := outlineOf(o.x, o.y, o.w, o.h, o.r)
	alpha := int(o.from & 255)
	same := o.pic.w == int(o.w) && o.pic.h == int(o.h) && !o.pic.soft
	for y := b.y0; y < b.y1; y++ {
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		x0, x1 := line.solid(y)
		if o.r == 0 {
			x0, x1 = b.x0, b.x1
		}
		sy := (y - int(o.y)) * o.pic.h / max(int(o.h), 1)
		if sy < 0 || sy >= o.pic.h {
			continue
		}
		from := o.pic.pix[sy*o.pic.w*4 : (sy+1)*o.pic.w*4]
		if s, e := max(x0, b.x0), min(x1, b.x1); same && e > s {
			if part := from[(s-int(o.x))*4:]; alpha == 255 {
				copy(row[s*4:e*4], part)
			} else {
				cross(row[s*4:e*4], part, alpha)
			}
		}
		for x := b.x0; x < b.x1; x++ {
			inside := x >= x0 && x < x1
			if inside && same {
				x = min(x1, b.x1) - 1
				continue
			}
			k := alpha
			if !inside {
				c := 0.5 - line.dist(x, y)
				if c <= 0 {
					continue
				}
				k = int(float32(alpha)*min(c, 1) + 0.5)
			}
			sx := (x - int(o.x)) * o.pic.w / max(int(o.w), 1)
			if sx < 0 || sx >= o.pic.w {
				continue
			}
			q := from[sx*4:]
			if o.pic.soft {
				keep := 255 - int(q[3])*k/255
				for i := 0; i < 3; i++ {
					row[x*4+i] = byte(min((int(row[x*4+i])*keep+int(q[i])*k)/255, 255))
				}
				continue
			}
			blend(row[x*4:], int(q[2]), int(q[1]), int(q[0]), k)
		}
	}
}

// paintFrost blurs what is behind the shape, lifts its color and tints it. The
// blur runs on a quarter-size copy, which is both cheaper and smoother.
func (o *op) paintFrost(p *picture, d area) {
	b := o.box.cut(d)
	if b.empty() {
		return
	}
	const k = 4
	w, h := (b.x1-b.x0+k-1)/k, (b.y1-b.y0+k-1)/k
	small := make([]float32, w*h*3)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum [3]float32
			for j := 0; j < k; j += 2 {
				for i := 0; i < k; i += 2 {
					q := p.pix[(min(b.y0+y*k+j, b.y1-1)*p.w+min(b.x0+x*k+i, b.x1-1))*4:]
					sum[0] += float32(q[0])
					sum[1] += float32(q[1])
					sum[2] += float32(q[2])
				}
			}
			i := (y*w + x) * 3
			small[i], small[i+1], small[i+2] = sum[0]/4, sum[1]/4, sum[2]/4
		}
	}
	reach := max(int(o.s)/k, 1)
	for pass := 0; pass < 2; pass++ {
		small = smear(small, w, h, reach)
	}
	line := outlineOf(o.x, o.y, o.w, o.h, o.r)
	for y := b.y0; y < b.y1; y++ {
		tr, tg, tb, ta := o.tone(y)
		mix := float32(ta) / 255
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		fy := max((float32(y-b.y0)+0.5)/k-0.5, 0)
		y0 := min(int(fy), h-1)
		y1 := min(y0+1, h-1)
		fy -= float32(y0)
		for x := b.x0; x < b.x1; x++ {
			c := 0.5 - line.dist(x, y)
			if c <= 0 {
				continue
			}
			c = min(c, 1)
			fx := max((float32(x-b.x0)+0.5)/k-0.5, 0)
			x0 := min(int(fx), w-1)
			x1 := min(x0+1, w-1)
			fx -= float32(x0)
			var v [3]float32
			for i := range v {
				top := small[(y0*w+x0)*3+i]*(1-fx) + small[(y0*w+x1)*3+i]*fx
				low := small[(y1*w+x0)*3+i]*(1-fx) + small[(y1*w+x1)*3+i]*fx
				v[i] = top*(1-fy) + low*fy
			}
			gray := v[0]*0.11 + v[1]*0.59 + v[2]*0.30
			for i, t := range [3]int{tb, tg, tr} {
				s := min(max(gray+(v[i]-gray)*1.5, 0), 255)
				s += (float32(t) - s) * mix
				q := &row[x*4+i]
				*q = byte(float32(*q) + (s-float32(*q))*c + 0.5)
			}
		}
	}
}

// smear is one box blur in each direction.
func smear(in []float32, w, h, r int) []float32 {
	pass := func(in []float32, w, h int, step, line int) []float32 {
		out := make([]float32, len(in))
		for l := 0; l < h; l++ {
			for c := 0; c < 3; c++ {
				at := func(i int) float32 { return in[l*line+min(max(i, 0), w-1)*step+c] }
				var sum float32
				for i := -r; i <= r; i++ {
					sum += at(i)
				}
				for i := 0; i < w; i++ {
					out[l*line+i*step+c] = sum / float32(2*r+1)
					sum += at(i+r+1) - at(i-r)
				}
			}
		}
		return out
	}
	return pass(pass(in, w, h, 3, w*3), h, w, w*3, 3)
}

// scaled resizes with an average over each source block, so small thumbnails stay
// sharp. Enlarging needs only the pixels around each point.
func (p *picture) scaled(w, h int) *picture {
	if w == p.w && h == p.h || w <= 0 || h <= 0 {
		return p
	}
	out := newPicture(w, h)
	out.soft = p.soft
	n := 3
	if w >= p.w && h >= p.h {
		n = 1
	}
	type step struct {
		at, next int
		part     uint32 // Of 256.
	}
	steps := func(size, from int) []step {
		list := make([]step, size*n)
		for i := range list {
			v := max((2*i+1)*from*128/len(list)-128, 0)
			at := min(v>>8, from-1)
			list[i] = step{at, min(at+1, from-1), uint32(v & 255)}
		}
		return list
	}
	across, down := steps(w, p.w), steps(h, p.h)
	scale := uint64(1<<16/(n*n) + n/3) // Divides by the number of samples.
	parts := max(min(painters, h/16), 1)
	inBands(parts, func(part int) {
		var kept [8][]uint32 // Source rows that are already resized across.
		var row [8]int
		line := func(y int) []uint32 {
			k := y & 7
			if kept[k] == nil {
				kept[k] = make([]uint32, w*4)
			} else if row[k] == y {
				return kept[k]
			}
			row[k] = y
			to, from := kept[k], p.pix[y*p.w*4:(y+1)*p.w*4]
			for x := 0; x < w; x++ {
				var sum [4]uint32
				for _, s := range across[x*n : x*n+n] {
					a, b, l := from[s.at*4:s.at*4+4:s.at*4+4], from[s.next*4:s.next*4+4:s.next*4+4], 256-s.part
					sum[0] += uint32(a[0])*l + uint32(b[0])*s.part
					sum[1] += uint32(a[1])*l + uint32(b[1])*s.part
					sum[2] += uint32(a[2])*l + uint32(b[2])*s.part
					sum[3] += uint32(a[3])*l + uint32(b[3])*s.part
				}
				copy(to[x*4:x*4+4], sum[:])
			}
			return to
		}
		sum := make([]uint32, w*4)
		for y := h * part / parts; y < h*(part+1)/parts; y++ {
			clear(sum)
			for _, s := range down[y*n : y*n+n] {
				a, b := line(s.at), line(s.next)
				a, b = a[:len(sum)], b[:len(sum)]
				for i := range sum {
					sum[i] += a[i]*(256-s.part) + b[i]*s.part
				}
			}
			to := out.pix[y*w*4 : (y+1)*w*4]
			for i, v := range sum {
				to[i] = byte((uint64(v)*scale + 1<<31) >> 32)
			}
		}
	})
	return out
}

// inBands runs n parts of a picture side by side.
func inBands(n int, run func(part int)) {
	var work sync.WaitGroup
	for i := 1; i < n; i++ {
		work.Add(1)
		go func() { defer work.Done(); run(i) }()
	}
	run(0)
	work.Wait()
}
