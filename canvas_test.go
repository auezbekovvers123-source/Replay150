package main

import (
	"math"
	"math/rand"
	"testing"
)

// The window mixes two pixels in one step. Every possible result must be the
// exactly rounded one, or colors would drift.
func TestColorMixing(t *testing.T) {
	for a := 0; a < 256; a++ {
		for c := 0; c < 256; c++ {
			mix := mixOf(c, 255-c, c, a)
			var row, from [16]byte
			for p := 0; p < 256; p += 4 {
				for i := range row {
					row[i] = byte(p + i/4)
				}
				for i := range from {
					from[i] = byte([]int{c, 255 - c, c, 255}[i%4])
				}
				other := row
				mix.all(row[:12]) // An odd number of pixels.
				cross(other[:12], from[:12], a)
				for i, got := range row {
					want := p + i/4
					if i < 12 {
						want = (want*(255-a) + int(from[i%4])*a + 127) / 255
					}
					if int(got) != want || int(other[i]) != want {
						t.Fatalf("%d and %d by %d: %d and %d, not %d", p+i/4, from[i%4], a, got, other[i], want)
					}
				}
			}
		}
	}
	row := make([]byte, 4*7+4)
	flood(row[:4*7], 1, 2, 3)
	for i, v := range row {
		if want := []byte{3, 2, 1, 255}[i%4]; i < 28 && v != want || i >= 28 && v != 0 {
			t.Fatal(row)
		}
	}
}

func TestCornerShape(t *testing.T) {
	c := corner{r: 40, smooth: true}
	for y := float32(0.1); y < 60; y += 0.37 {
		for x := float32(0.1); x < 60; x += 0.41 {
			want := math.Pow(math.Pow(float64(x), 2.5)+math.Pow(float64(y), 2.5), 1/2.5) - 40
			if got := float64(c.dist(x, y)); math.Abs(got-want) > 0.001 {
				t.Fatalf("%v,%v: %v, not %v", x, y, got, want)
			}
		}
	}
}

func TestScaledPictures(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for _, size := range [][4]int{{320, 180, 232, 131}, {320, 180, 1240, 698}, {97, 61, 31, 90}, {64, 64, 30, 30}, {5, 3, 40, 40}, {1, 1, 9, 9}, {40, 40, 1, 1}} {
		p := newPicture(size[0], size[1])
		for y := 0; y < p.h; y++ {
			for x := 0; x < p.w; x++ {
				q := p.pix[(y*p.w+x)*4:]
				q[0], q[1], q[2], q[3] = byte(x*3), byte(random.Intn(256)), byte((x/3+y/3)%2*255), 255
			}
		}
		w, h := size[2], size[3]
		got := p.scaled(w, h)
		n := 3
		if w >= p.w && h >= p.h {
			n = 1
		}
		point := func(i, size, from int) (int, int, float64) {
			v := max((float64(i)+0.5)*float64(from)/float64(size*n)-0.5, 0)
			at := min(int(v), from-1)
			return at, min(at+1, from-1), v - float64(at)
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				for k := 0; k < 4; k++ {
					sum := 0.0
					for j := 0; j < n; j++ {
						y0, y1, fy := point(y*n+j, h, p.h)
						for i := 0; i < n; i++ {
							x0, x1, fx := point(x*n+i, w, p.w)
							v := func(x, y int) float64 { return float64(p.pix[(y*p.w+x)*4+k]) }
							sum += (v(x0, y0)*(1-fx)+v(x1, y0)*fx)*(1-fy) + (v(x0, y1)*(1-fx)+v(x1, y1)*fx)*fy
						}
					}
					want := sum / float64(n*n)
					if d := math.Abs(float64(got.pix[(y*w+x)*4+k]) - want); d > 2.6 || k == 3 && d > 0.01 {
						t.Fatalf("%v: %d,%d channel %d is %d, not %.1f", size, x, y, k, got.pix[(y*w+x)*4+k], want)
					}
				}
			}
		}
	}
}
