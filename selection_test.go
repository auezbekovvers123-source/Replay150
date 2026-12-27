package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSourceAndCompatibility(t *testing.T) {
	c := defaults
	c.Height = 0
	c.Encoder = compatibility
	a := strings.Join(c.args(1), " ")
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
