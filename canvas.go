package main

import (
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
		for _, o := range next {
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
	var work sync.WaitGroup
	for i := 0; i < n; i++ {
		strip := area{d.x0, d.y0 + (d.y1-d.y0)*i/n, d.x1, d.y0 + (d.y1-d.y0)*(i+1)/n}
		run := func() {
			for k := range ops {
				if b := ops[k].box.cut(strip); !b.empty() {
					ops[k].paint(c.picture, b)
				}
			}
		}
		if n == 1 {
			run()
			return
		}
		work.Add(1)
		go func() { defer work.Done(); run() }()
	}
	work.Wait()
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
	q = q[:3:3]
	q[0] = byte(int(q[0]) + ((b-int(q[0]))*a+127)/255)
	q[1] = byte(int(q[1]) + ((g-int(q[1]))*a+127)/255)
	q[2] = byte(int(q[2]) + ((r-int(q[2]))*a+127)/255)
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
	const n = 2.5
	return float32(math.Pow(math.Pow(float64(x), n)+math.Pow(float64(y), n), 1/n)) - c.r
}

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
			for i := x0 * 4; i < x1*4; i += 4 {
				row[i], row[i+1], row[i+2] = byte(bl), byte(g), byte(r)
			}
		} else {
			for i := x0 * 4; i < x1*4; i += 4 {
				blend(row[i:], r, g, bl, a)
			}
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
	for y := b.y0; y < b.y1; y++ {
		row := p.pix[y*p.w*4 : (y+1)*p.w*4]
		x0, x1 := above.solid(y)
		for x := b.x0; x < b.x1; x++ {
			if x >= x0 && x < x1 {
				x = min(x1, b.x1) - 1 // Covered by the shape itself.
				continue
			}
			d := line.dist(x, y)
			if k := 1 - max(d, 0)/o.s; k > 0 {
				blend(row[x*4:], r, g, bl, int(a*k*k*k+0.5))
			}
		}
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
		if same && alpha == 255 && x1 > x0 {
			s, e := max(x0, b.x0), min(x1, b.x1)
			if e > s {
				copy(row[s*4:e*4], from[(s-int(o.x))*4:])
			}
		}
		for x := b.x0; x < b.x1; x++ {
			inside := x >= x0 && x < x1
			if inside && same && alpha == 255 {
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

// scaled resizes with an average over each source block, so small thumbnails stay sharp.
func (p *picture) scaled(w, h int) *picture {
	if w == p.w && h == p.h || w <= 0 || h <= 0 {
		return p
	}
	out := newPicture(w, h)
	out.soft = p.soft
	const n = 3
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var sum [4]float32
			for j := 0; j < n; j++ {
				fy := max((float32(y)+(float32(j)+0.5)/n)*float32(p.h)/float32(h)-0.5, 0)
				y0 := min(int(fy), p.h-1)
				y1 := min(y0+1, p.h-1)
				fy -= float32(y0)
				for i := 0; i < n; i++ {
					fx := max((float32(x)+(float32(i)+0.5)/n)*float32(p.w)/float32(w)-0.5, 0)
					x0 := min(int(fx), p.w-1)
					x1 := min(x0+1, p.w-1)
					fx -= float32(x0)
					a, b := p.pix[(y0*p.w+x0)*4:], p.pix[(y0*p.w+x1)*4:]
					c, d := p.pix[(y1*p.w+x0)*4:], p.pix[(y1*p.w+x1)*4:]
					for k := range sum {
						sum[k] += (float32(a[k])*(1-fx)+float32(b[k])*fx)*(1-fy) + (float32(c[k])*(1-fx)+float32(d[k])*fx)*fy
					}
				}
			}
			q := out.pix[(y*w+x)*4:]
			for k := range sum {
				q[k] = byte(sum[k]/(n*n) + 0.5)
			}
		}
	}
	return out
}
