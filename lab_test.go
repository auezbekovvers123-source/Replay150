package main

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"strings"
	"testing"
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
	if !strings.HasPrefix(r.Answer(), "Whole screen is better") {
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
	for _, arms := range [][]int{{0, 1, 2, 3}, {0, 1, 2}, {0, 1, 3}} {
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
	if err != nil || strings.Contains(string(page), "<script>") || !strings.Contains(string(page), "Whole screen is better here") {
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
