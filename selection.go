package main

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
)

type localReport struct {
	GPUs             []string
	AMDCPUConversion []bool
	Runs             []struct {
		Mode, Failure, CapturePath string
		LossPct       float64
		Main          struct{ FPS, Low1 float64 }
	}
}

func (r localReport) matches(names []string) bool {
	if len(names) == 0 || len(r.GPUs) != len(names) {
		return false
	}
	for i, x := range names {
		if x != r.GPUs[i] {
			return false
		}
	}
	return true
}
func (r localReport) pick(c settings) (int, bool) {
	if c.Height == 0 || c.Codec != 0 {
		return 0, false
	}
	size := fmt.Sprintf("%dp%d", c.Height, c.FPS)
	var direct int
	var path string
	var losses, lows [2][]float64
	for _, x := range r.Runs {
		if x.Failure != "" || x.Main.FPS <= 0 || x.Main.Low1 <= 0 {
			continue
		}
		for i, mode := range []string{"NVENC ", "AMF "} {
			if x.Mode == mode+size {
				if i == 1 {
					if len(losses[1]) != 0 && path != x.CapturePath { return 0, false }
					path = x.CapturePath
				}
				if i == 1 && x.CapturePath == "D3D11 to AMF" {
					direct++
				}
				losses[i] = append(losses[i], x.LossPct)
				lows[i] = append(lows[i], x.Main.Low1)
			}
		}
	}
	for i := range lows {
		if len(lows[i]) != 3 {
			return 0, false
		}
		sort.Float64s(losses[i])
		sort.Float64s(lows[i])
	}
	// Favor frame consistency when 1% lows differ materially.
	if lows[1][1] < 0.95*lows[0][1] || (lows[0][1] >= 0.95*lows[1][1] && losses[0][1] <= losses[1][1]) {
		return 0, true
	}
	for i, s := range strings.Fields("720p30 1080p60 720p60 1080p30") {
		if s == size && i < len(r.AMDCPUConversion) && r.AMDCPUConversion[i] {
			// A small difference in median loss can be run-to-run noise.
			// Avoid downloading every frame unless the CPU path has a clear lead.
			if lows[0][1] >= 0.95*lows[1][1] && losses[0][1]-losses[1][1] < 1 {
				return 0, true
			}
			return compatibility, true
		}
	}
	if direct == 3 {
		return directAMF, true
	}
	return radeon, true
}
// startWith tries the encoder that measured best, then every other one.
func startWith(best int) []int {
	list := []int{best}
	for _, e := range []int{0, radeon, directAMF, compatibility} {
		if e != best {
			list = append(list, e)
		}
	}
	return list
}
// noScaler is set once the AMD driver refused scale_d3d11, which will not change
// while Windows runs. The other AMD encoders do without it.
var noScaler atomic.Bool

func scalerRefused(encoder int, said string) bool {
	if encoder != radeon || !strings.Contains(said, "Could not create the texture") {
		return false
	}
	noScaler.Store(true)
	return true
}
func usable(list []int) (out []int) {
	for _, e := range list {
		if e != radeon || !noScaler.Load() {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return list
	}
	return
}
func plan(c settings, nv, amd bool, r localReport) []int {
	switch c.Encoder {
	case automatic:
		if amd && !nv {
			return []int{radeon, directAMF, compatibility}
		}
		if nv && !amd {
			return []int{0}
		}
		if best, ok := r.pick(c); ok && best != 0 {
			if best == compatibility {
				return []int{compatibility, 0}
			}
			if best == directAMF {
				return []int{directAMF, 0, radeon, compatibility}
			}
			return []int{radeon, 0, directAMF, compatibility}
		}
		return []int{0, radeon, directAMF, compatibility}
	case radeon:
		return []int{radeon, directAMF, compatibility}
	default:
		return []int{c.Encoder}
	}
}
