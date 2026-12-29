//go:build benchmark

package main

import (
	"bytes"
	"fmt"
	"html/template"
	"math"
	"os/exec"
	"strings"
	"testing"
)

func TestFrameStats(t *testing.T) {
	a := make([]float64, 1000)
	for i := range a {
		a[i] = 10
	}
	a[0] = 100
	m := measure(a)
	if m.MaxMS != 100 || m.Low01 != 10 || math.Abs(m.Low1-1000./19) > 0.0001 || math.Abs(m.FPS-1000000./10090) > 0.0001 {
		t.Fatal(m)
	}
}
func TestReport(t *testing.T) {
	var r report
	for i := 0; i < 3; i++ {
		r.Runs = append(r.Runs, result{Mode: "NVENC 720p30", LossPct: 8}, result{Mode: "AMF 720p30", LossPct: 2}, result{Mode: "AMF 1080p60", Failure: "<bad>"})
	}
	r.recommend()
	if !strings.Contains(r.Advice[0], "Auto needs") || !strings.Contains(r.Advice[1], "Need three") {
		t.Fatal(r.Advice)
	}
	tpl, e := template.New("report").Funcs(template.FuncMap{"remain": func(x float64) float64 { return 100 - x }}).Parse(reportPage)
	if e != nil {
		t.Fatal(e)
	}
	var buf bytes.Buffer
	if e = tpl.Execute(&buf, r); e != nil || !strings.Contains(buf.String(), "&lt;bad&gt;") {
		t.Fatal(e)
	}
}

func TestVideoMotion(t *testing.T) {
	// Six seconds are judged by the first picture of each second, two in full.
	for _, length := range []int{2, 6} {
		for src, want := range map[string]error{"color=black:": errBlack, "color=blue:": errStill, "testsrc2=": nil} {
			b, e := ff("-v", "error", "-f", "lavfi", "-i", fmt.Sprintf("%ssize=320x180:rate=30:duration=%d", src, length), "-c:v", "libx264", "-threads", "1", "-g", "30", "-bf", "0", "-pat_period", "9999", "-f", "mpegts", "pipe:1").Output()
			if e != nil {
				t.Fatal(e)
			}
			r := &ring{}
			r.read(bytes.NewReader(b))
			runs := 0
			e = r.motionCheck(func(a ...string) *exec.Cmd { runs++; return ff(a...) })
			if e != want || runs != 1 || r.readers != 0 {
				t.Fatalf("%s %d s: %v, %d runs", src, length, e, runs)
			}
			// An encoder without marked key pictures is still judged, not failed.
			e = r.motionCheck(func(a ...string) *exec.Cmd {
				if strings.Contains(strings.Join(a, " "), "nokey") {
					return ff("-v", "error", "-f", "lavfi", "-i", "color=black", "-frames:v", "0", "-f", "rawvideo", "pipe:1")
				}
				return ff(a...)
			})
			if e != want {
				t.Fatalf("%s %d s without key pictures: %v", src, length, e)
			}
		}
	}
}

func TestAdviceMatchesAuto(t *testing.T) {
	r := report{AMDCPUConversion: []bool{true, true}}
	for i := 0; i < 3; i++ {
		r.Runs = append(r.Runs,
			result{Mode: "NVENC 1080p60", LossPct: 4.14, Main: metrics{FPS: 504, Low1: 265.5}},
			result{Mode: "AMF 1080p60", LossPct: 0.74, Main: metrics{FPS: 523, Low1: 235.3}},
			result{Mode: "NVENC 720p30", LossPct: 1.98, Main: metrics{FPS: 515, Low1: 271.3}},
			result{Mode: "AMF 720p30", LossPct: 0.15, Main: metrics{FPS: 525, Low1: 276.2}})
	}
	r.recommend()
	if len(r.Summary) != 2 || r.Summary[0].Choice != captureName(compatibility) || r.Summary[1].Choice != captureName(0) {
		t.Fatal(r.Summary)
	}
	tpl, err := template.New("summary").Funcs(template.FuncMap{"remain": func(x float64) float64 { return 100 - x }}).Parse(reportPage)
	var buf bytes.Buffer
	if err != nil {
		t.Fatal(err)
	}
	if err := tpl.Execute(&buf, r); err != nil || !strings.Contains(buf.String(), "265.5 / 235.3") {
		t.Fatal("missing comparison", err)
	}
}
