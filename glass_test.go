package main

import (
	"testing"
	"time"
)

// Text must stay readable wherever the glass or the light behind it is brightest.
func TestGlassTextContrast(t *testing.T) {
	back := backdrop(900, 600)
	card := back.crop(0, 0, 900, 600)
	cardGlass.pane(card, back, 12, 12, 876, 576)
	worst := func(p *picture, color uint32, inset int) float64 {
		low := 99.0
		for y := inset; y < p.h-inset; y += 3 {
			for x := inset; x < p.w-inset; x += 3 {
				low = min(low, contrast(color, p.at(p.x+x, p.y+y)))
			}
		}
		return low
	}
	check := func(name string, p *picture, color uint32, inset int) {
		if v := worst(p, color, inset); v < 4.5 {
			t.Errorf("%s contrast %.2f", name, v)
		}
	}
	check("title on backdrop", back, textColor, 0)
	check("caption on backdrop", back, mutedColor, 0)
	check("text on card", card, textColor, 30)
	check("caption on card", card, mutedColor, 30)
	for _, c := range []struct {
		name  string
		g     glass
		color uint32
	}{{"button", buttonGlass, textColor}, {"hover", hoverGlass, textColor}, {"pressed", pressedGlass, textColor}, {"chosen", chosenGlass, textColor}, {"primary", mintGlass, inkColor}, {"primary hover", mintHotGlass, inkColor}, {"field", fieldGlass, textColor}} {
		p := card.crop(0, 0, 900, 600)
		c.g.pane(p, card, 0, 0, 900, 600)
		check(c.name, p, c.color, 30)
	}
}

func TestGlassStaysInsideItsShape(t *testing.T) {
	src := newPicture(0, 0, 60, 60)
	for i := range src.pix {
		src.pix[i] = 40
	}
	dst := src.crop(0, 0, 60, 60)
	glass{radius: 20, bevel: 8, bend: 30, tint: 0xffffff, fill: 0.5, rim: 1}.pane(dst, src, 10, 10, 40, 40)
	for _, at := range [][2]int{{0, 0}, {9, 30}, {11, 11}, {48, 48}} {
		if dst.at(at[0], at[1])[0] != 40 {
			t.Errorf("painted outside the corner at %v", at)
		}
	}
	if dst.at(30, 30)[0] < 120 {
		t.Error("center was not tinted")
	}
	// A crop beyond the window edge repeats it instead of failing.
	if p := src.crop(-5, -5, 80, 80); p.at(74, 74)[0] != 40 {
		t.Error("crop past the edge")
	}
}

func TestGlassEdgeBendsLight(t *testing.T) {
	src := newPicture(0, 0, 100, 100)
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			for i := 0; i < 3; i++ {
				src.at(x, y)[i] = byte(x * 2)
			}
		}
	}
	dst := src.crop(0, 0, 100, 100)
	glass{radius: 10, bevel: 12, bend: 20}.pane(dst, src, 10, 10, 80, 80)
	if dst.at(12, 50)[1] <= src.at(12, 50)[1]+10 {
		t.Error("left edge shows no refraction")
	}
	if dst.at(50, 50)[1] != src.at(50, 50)[1] {
		t.Error("flat center should be clear")
	}
}

// A page is drawn once per visit. Generous limit: CI is slow and uses the race detector.
func TestGlassPageCost(t *testing.T) {
	start := time.Now()
	back := backdrop(1800, 1200)
	page := back.crop(0, 0, 1800, 1200)
	g := cardGlass.scaled(192)
	g.pane(page, back, 24, 24, 336, 1152)
	g.pane(page, back, 392, 152, 1376, 1024)
	spent := time.Since(start)
	t.Logf("one page at 200%% scale: %v", spent)
	if spent > 5*time.Second {
		t.Error("too slow")
	}
}

func TestFriendlyStatus(t *testing.T) {
	for in, want := range map[string]string{
		"": "Starting recorder…",
		"Game + audio | 720p 60 FPS | NVIDIA NVENC | 96 s, 52 MB":                                   "Recording game and sound",
		"Game only | 720p 60 FPS | NVIDIA NVENC | Adaptive 30/60 FPS | Battery saver | 96 s, 52 MB": "Recording game  ·  Adaptive 30/60 FPS  ·  Battery saver",
		"Game unfocused | 96 s ready to save":                                                       "Game in the background. 96 s ready to save",
		"No frames | try borderless window":                                                         "No frames. Try borderless window",
		"Paused":                                                                                    "Paused",
	} {
		if got := statusLine(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
	if got := saveLine("Saved 2026-12-23 18-43-07.123.mp4 in 412 ms"); got != "Saved 23 Dec at 18:43 in 0.4 s" {
		t.Error(got)
	}
	if got := saveLine("Saved 2026-12-23 18-43-07.123 test.mp4 in 1412 ms"); got != "Test clip saved 23 Dec at 18:43 in 1.4 s" {
		t.Error(got)
	}
	if got := saveLine("Save failed. Disk full"); got != "Save failed. Disk full" {
		t.Error(got)
	}
}

func TestWindowFitsSmallScreens(t *testing.T) {
	for _, c := range [][4]int{{96, 1920, 1040, 96}, {120, 1366, 728, 110}, {144, 1920, 1040, 144}, {192, 1920, 1040, 160}} {
		if got := fitScale(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %d", c, got)
		}
	}
}
