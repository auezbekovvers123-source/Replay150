package main

import (
	_ "embed"
	"image"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// Inter by Rasmus Andersson, reduced to Latin, Greek and Cyrillic. Other scripts
// come from the fonts Windows already has, opened only when one is needed.

//go:embed assets/Inter-Regular.ttf
var regularData []byte

//go:embed assets/Inter-Medium.ttf
var mediumData []byte

//go:embed assets/Inter-SemiBold.ttf
var semiboldData []byte

//go:embed assets/InterDisplay-Bold.ttf
var displayData []byte

type weight uint8

const (
	regular weight = iota
	medium
	semibold
	display
	borrowed // First font from Windows.
)

type style struct {
	weight weight
	size   float32 // Points at 100%.
	color  ink
	even   bool // Digits share one width, so a running clock does not wobble.
}

type glyphKey struct {
	font  weight
	index sfnt.GlyphIndex
	size  float32
	part  uint8 // Quarter pixels.
}
type letter struct {
	font  weight
	index sfnt.GlyphIndex
	x     float32
}
type textKey struct {
	weight weight
	size   float32
	even   bool
	s      string
}
type textLine struct {
	letters []letter
	width   float32
}
type typesetter struct {
	scale  float32
	fonts  []*sfnt.Font
	buffer sfnt.Buffer
	glyphs map[glyphKey]*mask
	lines  map[textKey]*textLine
	icons  map[string]*mask
	sought bool
}

func newTypesetter(scale float32) *typesetter {
	t := &typesetter{}
	for _, data := range [][]byte{regularData, mediumData, semiboldData, displayData} {
		f, err := sfnt.Parse(data)
		if err != nil {
			panic(err)
		}
		t.fonts = append(t.fonts, f)
	}
	t.rescale(scale)
	return t
}
func (t *typesetter) rescale(scale float32) {
	t.scale = scale
	t.glyphs, t.lines, t.icons = map[glyphKey]*mask{}, map[textKey]*textLine{}, map[string]*mask{}
}

// borrow opens the Windows fonts that cover other scripts and symbols.
func (t *typesetter) borrow() {
	t.sought = true
	dir := os.Getenv("SystemRoot") + `\Fonts\`
	for _, name := range []string{"segoeui.ttf", "seguisym.ttf", "msyh.ttc", "YuGothM.ttc", "malgun.ttf", "msgothic.ttc"} {
		f, err := os.Open(dir + name) // Stays open: glyphs are read on demand.
		if err != nil {
			continue
		}
		if c, err := sfnt.ParseCollectionReaderAt(f); err == nil {
			if font, err := c.Font(0); err == nil {
				t.fonts = append(t.fonts, font)
				continue
			}
		}
		f.Close()
	}
}
func (t *typesetter) find(w weight, r rune) (weight, sfnt.GlyphIndex) {
	if i, err := t.fonts[w].GlyphIndex(&t.buffer, r); err == nil && i != 0 {
		return w, i
	}
	if !t.sought {
		t.borrow()
	}
	for k := int(borrowed); k < len(t.fonts); k++ {
		if i, err := t.fonts[k].GlyphIndex(&t.buffer, r); err == nil && i != 0 {
			return weight(k), i
		}
	}
	return w, 0
}

// lay places the letters of one line. Positions are device pixels.
func (t *typesetter) lay(s string, st style) *textLine {
	key := textKey{st.weight, st.size, st.even, s}
	if l := t.lines[key]; l != nil {
		return l
	}
	if len(t.lines) > 3000 {
		t.lines = map[textKey]*textLine{}
	}
	size := st.size * t.scale
	ppem := fixed.Int26_6(size * 64)
	// Inter's own tracking curve: tighter as text grows.
	track := (-0.0223 + 0.185*float32(math.Exp(-0.1745*float64(st.size)))) * size
	if st.weight == display {
		track = -0.012 * size
	}
	digit := float32(0)
	if st.even {
		for r := '0'; r <= '9'; r++ {
			if a, err := t.fonts[st.weight].GlyphAdvance(&t.buffer, t.glyph(st.weight, r), ppem, 0); err == nil {
				digit = max(digit, float32(a)/64)
			}
		}
	}
	l := &textLine{}
	var last sfnt.GlyphIndex
	lastFont := weight(255)
	x := float32(0)
	for _, r := range s {
		if r == '\u00a0' {
			r = ' '
		}
		font, index := t.find(st.weight, r)
		f := t.fonts[font]
		if font == lastFont && !st.even {
			if k, err := f.Kern(&t.buffer, last, index, ppem, 0); err == nil {
				x += float32(k) / 64
			}
		}
		a, err := f.GlyphAdvance(&t.buffer, index, ppem, 0)
		if err != nil {
			continue
		}
		wide := float32(a) / 64
		at := x
		if st.even && r >= '0' && r <= '9' {
			at += (digit - wide) / 2
			wide = digit
		}
		l.letters = append(l.letters, letter{font, index, at})
		x += wide + track
		last, lastFont = index, font
	}
	l.width = max(x-track, 0)
	t.lines[key] = l
	return l
}
func (t *typesetter) glyph(w weight, r rune) sfnt.GlyphIndex {
	i, _ := t.fonts[w].GlyphIndex(&t.buffer, r)
	return i
}
func (t *typesetter) width(s string, st style) float32 { return t.lay(s, st).width / t.scale }

// fit shortens a line with an ellipsis.
func (t *typesetter) fit(s string, st style, wide float32) string {
	if t.width(s, st) <= wide {
		return s
	}
	r := []rune(s)
	low, high := 0, len(r)
	for low < high {
		mid := (low + high + 1) / 2
		if t.width(strings.TrimSpace(string(r[:mid]))+"…", st) <= wide {
			low = mid
		} else {
			high = mid - 1
		}
	}
	return strings.TrimSpace(string(r[:low])) + "…"
}

// wrap breaks text into lines.
func (t *typesetter) wrap(s string, st style, wide float32) []string {
	var out []string
	for _, part := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(part) {
			next := word
			if line != "" {
				next = line + " " + word
			}
			if line != "" && t.width(next, st) > wide {
				out = append(out, line)
				next = word
			}
			for t.width(next, st) > wide && utf8.RuneCountInString(next) > 1 { // A path has no spaces.
				r := []rune(next)
				n := len(r) - 1
				for n > 1 && t.width(string(r[:n]), st) > wide {
					n--
				}
				out = append(out, string(r[:n]))
				next = string(r[n:])
			}
			line = next
		}
		out = append(out, line)
	}
	return out
}

func (t *typesetter) mask(l letter, size float32, part uint8) *mask {
	key := glyphKey{l.font, l.index, size, part}
	if m, ok := t.glyphs[key]; ok {
		return m
	}
	if len(t.glyphs) > 4000 {
		t.glyphs = map[glyphKey]*mask{}
	}
	var m *mask
	if segs, err := t.fonts[l.font].LoadGlyph(&t.buffer, l.index, fixed.Int26_6(size*t.scale*64), nil); err == nil && len(segs) > 0 {
		b := segs.Bounds()
		shift := float32(part) / 4
		x0, y0 := b.Min.X.Floor()-1, b.Min.Y.Floor()-1
		w, h := b.Max.X.Ceil()+2-x0, b.Max.Y.Ceil()+1-y0
		z := vector.NewRasterizer(w, h)
		at := func(p fixed.Point26_6) (float32, float32) {
			return float32(p.X)/64 - float32(x0) + shift, float32(p.Y)/64 - float32(y0)
		}
		for _, s := range segs {
			ax, ay := at(s.Args[0])
			bx, by := at(s.Args[1])
			cx, cy := at(s.Args[2])
			switch s.Op {
			case sfnt.SegmentOpMoveTo:
				z.ClosePath()
				z.MoveTo(ax, ay)
			case sfnt.SegmentOpLineTo:
				z.LineTo(ax, ay)
			case sfnt.SegmentOpQuadTo:
				z.QuadTo(ax, ay, bx, by)
			case sfnt.SegmentOpCubeTo:
				z.CubeTo(ax, ay, bx, by, cx, cy)
			}
		}
		z.ClosePath()
		m = rasterize(z, x0, y0, w, h)
	}
	t.glyphs[key] = m
	return m
}
func rasterize(z *vector.Rasterizer, x, y, w, h int) *mask {
	a := image.NewAlpha(image.Rect(0, 0, w, h))
	z.Draw(a, a.Bounds(), image.Opaque, image.Point{})
	return &mask{x, y, w, h, a.Pix}
}

// icon draws a symbol from its 256 unit grid.
func (t *typesetter) icon(name string, size float32) *mask {
	key := name + strconv.FormatFloat(float64(size), 'f', 2, 32)
	if m := t.icons[key]; m != nil {
		return m
	}
	n := int(math.Ceil(float64(size * t.scale)))
	k := size * t.scale / 256
	z := vector.NewRasterizer(n, n)
	f := strings.Fields(iconPaths[name])
	num := func(i int) float32 { v, _ := strconv.ParseFloat(f[i], 32); return float32(v) * k }
	for i := 0; i < len(f); {
		switch f[i] {
		case "M":
			z.MoveTo(num(i+1), num(i+2))
			i += 3
		case "L":
			z.LineTo(num(i+1), num(i+2))
			i += 3
		case "Q":
			z.QuadTo(num(i+1), num(i+2), num(i+3), num(i+4))
			i += 5
		case "C":
			z.CubeTo(num(i+1), num(i+2), num(i+3), num(i+4), num(i+5), num(i+6))
			i += 7
		default:
			z.ClosePath()
			i++
		}
	}
	m := rasterize(z, 0, 0, n, n)
	t.icons[key] = m
	return m
}
