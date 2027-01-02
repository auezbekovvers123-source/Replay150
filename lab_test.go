package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"
)

// madeUp is a PC whose true cost of recording is known.
func madeUp(seed int64, fps, noise, window, screen float64) labResult {
	r := rand.New(rand.NewSource(seed))
	res := labResult{Format: 1, Version: currentVersion, Kind: "game", Game: "Example", PC: labPC{GPU: "Card", CPU: "Chip"}}
	at, drift := int64(0), 1.0
	var all []labFrame
	for n, order := range labOrder([]int{armOff, armOffAgain, armWindow, armScreen}) {
		for _, arm := range order {
			drift *= 0.999 // The PC warms up.
			cost := map[int]float64{armWindow: window, armScreen: screen}[arm]
			ms := 1000 / (fps * drift * (1 - cost/100) * (1 + noise/100*r.NormFloat64()))
			b := labBlock{Round: n + 1, Arm: arm, From: at}
			for range 1500 {
				took := ms * (1 + 0.05*r.NormFloat64())
				all = append(all, labFrame{at: at, took: took, gpu: took * 0.97, shown: 10 + cost/2 + r.NormFloat64(), felt: -1, mode: "Hardware: Independent Flip"})
				at += int64(took * 10000)
			}
			b.To = at
			res.Blocks = append(res.Blocks, b)
		}
	}
	for i := range res.Blocks {
		res.Blocks[i].fill(all)
	}
	res.work()
	return res
}

func TestLabFindsTheTrueCost(t *testing.T) {
	r := madeUp(1, 200, 0.3, 8, 3)
	if r.Trust != "good" || len(r.Arms) != 2 || r.Capped {
		t.Fatalf("%+v", r.Control)
	}
	for i, want := range []float64{-8, -3} {
		if e := r.Arms[i].FPS; math.Abs(e.Mean-want) > 0.6 || !e.sure() {
			t.Fatal(i, e)
		}
	}
	if !strings.HasPrefix(r.Answer(), "Whole screen is best") {
		t.Fatal(r.Answer())
	}
}

// The ranges promise to hold the truth in 95 of 100 runs, so that is tested too.
func TestLabRangesKeepTheirPromise(t *testing.T) {
	held, invented := 0, 0
	const runs = 300
	for n := range int64(runs) {
		r := madeUp(n+10, 200, 1, 5, 0)
		if e := r.Arms[0].FPS; e.Low <= -5 && e.High >= -5 {
			held++
		}
		if r.Arms[1].FPS.sure() {
			invented++
		}
	}
	if held < runs*91/100 || held == runs || invented > runs*9/100 {
		t.Fatal(held, invented)
	}
}

func TestLabAdmitsNoise(t *testing.T) {
	r := madeUp(3, 200, 9, 2, 2)
	if r.Trust != "poor" || !strings.Contains(r.Answer(), "too busy") {
		t.Fatal(r.Trust, r.Control, r.Answer())
	}
	r.Blocks = r.Blocks[:12]
	if r.work(); r.Trust != "none" || len(r.Arms) != 0 {
		t.Fatal("three rounds gave an answer")
	}
}

func TestLabOrderIsBalanced(t *testing.T) {
	for _, arms := range [][]int{{0, 1, 2, 3}, {0, 1, 2}, {0, 1, 3}, {0, 1, 2, 4, 3}} {
		place, after := map[[2]int]int{}, map[[2]int]int{}
		plan := labOrder(arms)
		for _, order := range plan {
			for i, a := range order {
				place[[2]int{a, i}]++
				if i > 0 {
					after[[2]int{order[i-1], a}]++
				}
			}
		}
		if len(place) != len(arms)*len(arms) || len(after) != len(arms)*(len(arms)-1) {
			t.Fatal(arms, place, after)
		}
		for k, n := range place {
			if n != len(plan)/len(arms) {
				t.Fatal(arms, k, n)
			}
		}
		for k, n := range after {
			if n != len(plan)/len(arms) {
				t.Fatal(arms, "after", k, n)
			}
		}
	}
}

func TestLabReadsPresentMon(t *testing.T) {
	text := "Application,ProcessID,SwapChainAddress,PresentMode,CPUStartQPC,FrameTime,GPUBusy,DisplayLatency,AllInputToPhotonLatency\n"
	for i := range 5 {
		text += fmt.Sprintf("a.exe,1,0xA,Composed: Flip,%d,5.0,4.0,NA,NA\n", i*50)
	}
	text += "a.exe,1,0xB,Overlay,3,5,4,1,1\na.exe,1,0xA,Composed: Flip,900,5.0,4.0,12.5,30\na.exe,1,0xA,Comp"
	all, err := readFrames(strings.NewReader(text))
	if err != nil || len(all) != 6 || all[0].shown != -1 || all[5].felt != 30 || all[5].at != 900 {
		t.Fatal(all, err)
	}
	plain, err := readFrames(strings.NewReader("Application,SwapChainAddress,CPUStartQPC,FrameTime,CPUBusy\na.exe,0xA,7,4.5,1\n"))
	if err != nil || len(plain) != 1 || plain[0].took != 4.5 || plain[0].shown != -1 {
		t.Fatal(plain, err)
	}
	for _, bad := range []string{"", "Application,ProcessID\n1,2\n", strings.SplitAfter(text, "\n")[0]} {
		if _, err := readFrames(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestLabSaysWhenRecordingFallsBehind(t *testing.T) {
	if (labArm{Speed: 0.96}).SpeedText() != "" || (labArm{Speed: -1}).SpeedText() != "" || !strings.Contains((labArm{Speed: 0.6}).SpeedText(), "about 6 of") {
		t.Fatal()
	}
}

func TestLabPage(t *testing.T) {
	r := madeUp(1, 200, 0.3, 8, 3)
	r.Game = "<script>"
	page, err := r.page([]labResult{madeUp(2, 90, 0.4, 2, 6)})
	if err != nil || strings.Contains(string(page), "<script>") || !strings.Contains(string(page), "Whole screen is best here") {
		t.Fatal(err)
	}
	if to := os.Getenv("LAB_PAGE"); to != "" {
		os.WriteFile(to, page, 0600)
	}
	empty := labResult{}
	empty.work()
	if _, err := empty.page(nil); err != nil {
		t.Fatal(err)
	}
}

// Numbers like those of a laptop with an RTX 3060 and Radeon graphics.
func TestLabPicksTheBetterCard(t *testing.T) {
	run := func(nv, amd float64) labResult {
		r := labResult{Kind: "scene", Using: [len(armNames)]string{2: "NVIDIA", 4: "AMD"}, Encoders: [len(armNames)]int{2: 0, 4: radeon}}
		for n, order := range labOrder([]int{armOff, armOffAgain, armWindow, armOther}) {
			for i, arm := range order {
				small := 0.1 * float64(i%3)
				low := map[int]float64{armWindow: 180 * (1 - nv/100), armOther: 180 * (1 - amd/100)}[arm]
				if low == 0 {
					low = 180
				}
				r.Blocks = append(r.Blocks, labBlock{Round: n + 1, Arm: arm, FPS: 196 + small, Low1: low + small, Delay: 9 + small, Input: -1, GPU: 97})
			}
		}
		r.work()
		return r
	}
	r := run(27.4, 19.8)
	if r.winner() != radeon || r.Answer() != "Game window, AMD is best here" || !strings.Contains(r.Short(), "Game window, NVIDIA") {
		t.Fatal(r.winner(), r.Short())
	}
	if r := run(10, 25); r.winner() != 0 {
		t.Fatal(r.winner())
	}
	if r := run(20, 20); r.winner() != -1 || !strings.HasPrefix(r.Answer(), "Every method") {
		t.Fatal(r.winner(), r.Answer())
	}
	r = run(27.4, 19.8)
	for i := range r.Blocks {
		if r.Blocks[i].Arm == armOther {
			r.Blocks[i].Problem = "Recording stopped."
		}
	}
	if r.work(); r.comparedCards() || r.winner() != -1 {
		t.Fatal("one card alone was compared")
	}
	if s := adviceFor(radeon, 0); !strings.Contains(s, "choose Auto") {
		t.Fatal(s)
	}
	if s := adviceFor(radeon, radeon); strings.Contains(s, "choose") {
		t.Fatal(s)
	}
	if l := startWith(directAMF); len(l) != 4 || l[0] != directAMF || l[1] != 0 {
		t.Fatal(l)
	}
}

func TestLabGameFirst(t *testing.T) {
	run := func(loss, speed float64) labResult {
		r := labResult{Kind: "scene", GentleOf: armScreen, Using: [len(armNames)]string{2: "AMD", 3: "AMD"}}
		for n, order := range labOrder([]int{armOff, armOffAgain, armWindow, armScreen, armGentle}) {
			for i, arm := range order {
				small := 0.1 * float64(i%3)
				low := 173 * (1 - map[int]float64{armWindow: 15.7, armScreen: 7.8, armGentle: loss}[arm]/100)
				r.Blocks = append(r.Blocks, labBlock{Round: n + 1, Arm: arm, FPS: 191 + small, Low1: low + small, Delay: 9 + small, Input: -1, GPU: 97, Speed: speed})
			}
		}
		r.work()
		return r
	}
	r := run(2, 1)
	if wins, known := r.gentleWins(); !wins || !known || r.Answer() != "Whole screen, AMD, game first is best here" || r.comparedCards() {
		t.Fatal(wins, known, r.Answer())
	}
	for _, x := range [][2]float64{{7.8, 1}, {12, 1}, {2, 0.8}} { // No gain, worse, and a gain that loses video.
		r := run(x[0], x[1])
		if wins, known := r.gentleWins(); wins || !known {
			t.Fatal(x, wins, known)
		}
	}
}

func TestLabHookAdvice(t *testing.T) {
	for hook, want := range map[float64]string{2: "A hook costs less", 7.8: "A hook is not clearly", 15: "Whole screen costs less"} {
		r := labResult{Kind: "scene"}
		for n, order := range labOrder([]int{armOff, armOffAgain, armScreen, armHook}) {
			for i, arm := range order {
				low := 173 * (1 - map[int]float64{armScreen: 7.8, armHook: hook}[arm]/100)
				r.Blocks = append(r.Blocks, labBlock{Round: n + 1, Arm: arm, FPS: 191, Low1: low + 0.1*float64(i%3), Delay: 9, Input: -1, GPU: 97, Speed: 1})
			}
		}
		if r.work(); !strings.HasPrefix(r.hookAdvice(armScreen), want) || r.comparedCards() {
			t.Fatal(hook, r.hookAdvice(armScreen))
		}
	}
	c := defaults
	c.hook, c.hookSize, c.Encoder, c.Height, c.AudioKbps = `\\.\pipe\x`, [2]int{1920, 1080}, directAMF, 0, 0
	got := strings.Join(c.args(9, time.Now()), " ")
	if !strings.Contains(got, "-video_size 1920x1080") || !strings.Contains(got, "-filter_complex [0:v]setpts") || strings.Contains(got, "gfxcapture") || strings.Contains(got, "hw_device") || !strings.Contains(got, "h264_amf") {
		t.Fatal(got)
	}
}
