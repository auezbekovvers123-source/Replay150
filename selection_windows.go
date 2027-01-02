package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

var detectOnce sync.Once

func detectGPUs() { defer func() { recover() }(); a := gpu(); com(a, 2) }
func encoderPlan(c settings) []int { return usable(planFor(c)) }
func planFor(c settings) []int {
	if c.Encoder != automatic {
		return plan(c, false, false, localReport{})
	}
	detectOnce.Do(detectGPUs)
	if m := readMeasured(); m.Encoder >= 0 && nvidia && amdGPU {
		return startWith(m.Encoder)
	}
	dir := filepath.Join(os.Getenv("USERPROFILE"), "Videos", "Replay150 Benchmarks")
	files, _ := filepath.Glob(join(dir, "*.json"))
	for i := len(files) - 1; i >= 0 && i >= len(files)-20; i-- {
		info, e := os.Stat(files[i])
		if e != nil || info.Size() > 1<<20 {
			continue
		}
		b, e := os.ReadFile(files[i])
		var r localReport
		if e == nil && json.Unmarshal(b, &r) == nil && r.matches(adapters) {
			if _, ok := r.pick(c); ok {
				return plan(c, nvidia, amdGPU, r)
			}
		}
	}
	return plan(c, nvidia, amdGPU, localReport{})
}
