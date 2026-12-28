package main

import (
	"time"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSourceAndCompatibility(t *testing.T) {
	c := defaults
	c.Height = 0
	c.Encoder = compatibility
	a := strings.Join(c.args(1, time.Now()), " ")
	if !c.valid() || !strings.Contains(a, "width=-2:height=-2") || strings.Contains(a, "scale_aspect") || !strings.Contains(a, "hwdownload,format=bgra,format=nv12") || !strings.Contains(a, "h264_amf") {
		t.Fatal(a)
	}
	if plan(c, true, true, localReport{})[0] != compatibility {
		t.Fatal("compatibility")
	}
	c.Encoder = automatic
	if plan(c, false, true, localReport{})[0] != radeon {
		t.Fatal("AMD only")
	}
	if plan(c, true, false, localReport{})[0] != 0 {
		t.Fatal("NVIDIA only")
	}
}
func TestAutoChoice(t *testing.T) {
	var r localReport
	for i := 0; i < 3; i++ {
		var pair localReport
		if err := json.Unmarshal([]byte(`{"Runs":[{"Mode":"NVENC 720p30","LossPct":2,"Main":{"FPS":510,"Low1":250}},{"Mode":"AMF 720p30","LossPct":0.2,"Main":{"FPS":520,"Low1":265}}]}`), &pair); err != nil {
			t.Fatal(err)
		}
		r.Runs = append(r.Runs, pair.Runs...)
	}
	r.AMDCPUConversion = []bool{true}
	if e, ok := r.pick(defaults); !ok || e != compatibility {
		t.Fatal(e)
	}
	r.Runs[1].Failure = "black"
	if _, ok := r.pick(defaults); ok {
		t.Fatal("accepted failed run")
	}
}
func TestLocalReport(t *testing.T) {
	path := os.Getenv("REPLAY_TEST_REPORT")
	if path == "" {
		t.Skip()
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var r localReport
	if e = json.Unmarshal(b, &r); e != nil {
		t.Fatal(e)
	}
	c := defaults
	c.Encoder = automatic
	if plan(c, true, true, r)[0] != compatibility {
		t.Fatal("720p30")
	}
	c.Height = 1080
	c.FPS = 60
	if plan(c, true, true, r)[0] != 0 {
		t.Fatal("1080p60")
	}
}

func TestHybridPaths(t *testing.T) {
	c := defaults
	c.Encoder = automatic
	var r localReport
	if err := json.Unmarshal([]byte(`{"AMDCPUConversion":[true],"Runs":[
		{"Mode":"NVENC 720p30","LossPct":2,"Main":{"FPS":500,"Low1":250}},
		{"Mode":"AMF 720p30","LossPct":1.6,"Main":{"FPS":502,"Low1":251}}]}`), &r); err != nil {
		t.Fatal(err)
	}
	pair := r.Runs
	r.Runs = append(append(r.Runs, pair...), pair...)
	if p := plan(c, true, true, r); p[0] != 0 {
		t.Fatal("marginal CPU conversion win", p)
	}
	r.AMDCPUConversion[0] = false
	if p := plan(c, true, true, r); len(p) != 4 || p[0] != radeon || p[1] != 0 || p[2] != directAMF || p[3] != compatibility {
		t.Fatal("native fallback order", p)
	}
	r.AMDCPUConversion[0] = true
	for i := 1; i < 6; i += 2 {
		r.Runs[i].LossPct = 1
	}
	if p := plan(c, true, true, r); p[0] != compatibility {
		t.Fatal("clear CPU conversion win", p)
	}
	for _, height := range []int{0, 720, 1080} {
		for _, enc := range []int{0, radeon, directAMF, compatibility} {
			c.Height, c.Encoder = height, enc
			args := strings.Join(c.args(42, time.Now()), " ")
			if strings.Contains(args, "scale_d3d11=format=nv12") != (enc == radeon) || strings.Contains(args, "h264_amf") != (enc != 0) {
				t.Fatal(args)
			}
			if strings.Contains(args, "hwdownload") != (enc == compatibility) || !strings.Contains(args, "gfxcapture=hwnd=42") || !strings.Contains(args, "d3d11va=gpu:") {
				t.Fatal(args)
			}
		}
	}
}
