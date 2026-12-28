//go:build benchmark

package main

import (
	"bytes"
	"html/template"
	"math"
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
	for _, src := range []string{"color=black", "color=blue", "testsrc2"} {
		c := ff("-v", "error", "-f", "lavfi", "-i", src+"=size=320x180:rate=30:duration=2", "-c:v", "libx264", "-threads", "1", "-g", "30", "-bf", "0", "-pat_period", "9999", "-f", "mpegts", "pipe:1")
		if src != "testsrc2" {
			c.Args[6] = src + ":size=320x180:rate=30:duration=2"
		}
		b, e := c.Output()
		if e != nil {
			t.Fatal(e)
		}
		r := &ring{}
		r.read(bytes.NewReader(b))
		e = r.motionCheck(ff)
		if src == "testsrc2" && e != nil || src == "color=black" && e != errBlack || src == "color=blue" && e != errStill {
			t.Fatalf("%s %v", src, e)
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
