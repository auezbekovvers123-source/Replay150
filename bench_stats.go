//go:build benchmark

package main

import (
	"fmt"
	"encoding/json"
	"math"

	"sort"
)

type metrics struct{ FPS, Low1, Low01, MaxMS float64 }

func measure(a []float64) metrics {
	if len(a) == 0 {
		return metrics{}
	}
	sort.Float64s(a)
	rate := func(f float64) float64 {
		n := int(math.Ceil(float64(len(a)) * f))
		sum := 0.
		for _, x := range a[len(a)-n:] {
			sum += x
		}
		return float64(n) * 1000 / sum
	}
	return metrics{rate(1), rate(.01), rate(.001), a[len(a)-1]}
}

type result struct {
	CapturePath      string
	EncoderLoad      string
	Load             string
	Round            int
	Mode             string
	Main, SaveWindow metrics
	SaveMS, LossPct  float64
	RecordedSeconds  int64
	Failure          string
}
type comparison struct {
	Size, Choice string
	NVLoss, AMDLoss, NVLow, AMDLow, NVSave, AMDSave float64
}

type report struct {
	Summary []comparison
	Full             bool
	Previous         string
	AMDCPUConversion []bool
	Renderer         string
	GPUs             []string
	Runs             []result
	Advice           []string
	Probes           []string
}

func median(v []float64) float64 { sort.Float64s(v); return v[len(v)/2] }
func (r *report) recommend() {
	// Interpret exactly the fields the recorder reads from the saved JSON.
	var local localReport
	if data, err := json.Marshal(r); err == nil {
		_ = json.Unmarshal(data, &local)
	}
	for _, size := range []string{"720p30", "1080p60", "720p60", "1080p30"} {
		var a, b, al, bl, as, bs []float64
		for _, v := range r.Runs {
			if v.Failure != "" {
				continue
			}
			switch v.Mode {
			case "NVENC " + size:
				a = append(a, v.LossPct)
				al, as = append(al, v.Main.Low1), append(as, v.SaveMS)
			case "AMF " + size:
				b = append(b, v.LossPct)
				bl, bs = append(bl, v.Main.Low1), append(bs, v.SaveMS)
			}
		}
		note := "Need three valid runs per encoder to compare."
		if len(a) == 3 && len(b) == 3 {
			cfg := defaults
			fmt.Sscanf(size, "%dp%d", &cfg.Height, &cfg.FPS)
			if id, ok := local.pick(cfg); ok {
				r.Summary = append(r.Summary, comparison{size, captureName(id), median(a), median(b), median(al), median(bl), median(as), median(bs)})
				continue
			}
			d := median(a) - median(b)
			note = "Within 2 percentage points. Keep your current encoder."
			if math.Abs(d) >= 2 {
				winner := "NVENC"
				if d > 0 {
					winner = "AMF"
				}
				note = fmt.Sprintf("%s had %.1f percentage points less median FPS loss. Check low FPS before switching.", winner, math.Abs(d))
			}
		}
		r.Advice = append(r.Advice, size+" · "+note)
	}
}

const reportPage = `<!doctype html><meta charset=utf-8><title>Replay150 · Benchmark</title>
<style>body{background:#101418;color:#edf2f6;font:16px system-ui;max-width:1100px;margin:5vh auto;padding:24px}h1{letter-spacing:-1px}small,th{color:#9cb2bf}table{width:100%;border-collapse:collapse;font-variant-numeric:tabular-nums}td,th{text-align:right;padding:10px;border-bottom:1px solid #303943}td:nth-child(2){text-align:left}meter{accent-color:#5ef0ce;width:90px}b{color:#68dcca}em{color:#ffb484}</style>
<small>REPLAY150 &nbsp; / &nbsp; DIRECTX 11 &nbsp; / &nbsp; 1920 × 1080</small>
<h1>{{.Renderer}}</h1><p>Benchmark v7 · {{if .Full}}150 s with desktop audio{{else}}15 s without audio{{end}}. Paths show requested processing. Drivers may copy frames across GPUs.</p><p>Detected {{range .GPUs}} · {{.}}{{end}}</p>
{{if .Summary}}<h2>Auto encoder selection</h2>
<p>Median of three runs. Each pair shows NVIDIA first and AMD second. Auto prioritizes 1% lows when they differ by more than 5%.</p>
<table><tr><th>Mode</th><th>Auto choice</th><th>Loss %</th><th>1% low FPS</th><th>Save ms</th></tr>
{{range .Summary}}<tr><td>{{.Size}}</td><td><b>{{.Choice}}</b></td><td>{{printf "%.2f / %.2f" .NVLoss .AMDLoss}}</td><td>{{printf "%.1f / %.1f" .NVLow .AMDLow}}</td><td>{{printf "%.0f / %.0f" .NVSave .AMDSave}}</td></tr>{{end}}</table>{{end}}
{{if .Probes}}<details><summary>Capture fallback diagnostics</summary>{{range .Probes}}<p>{{.}}</p>{{end}}</details>{{end}}
{{range .Advice}}<p><b>{{.}}</b></p>{{end}}
<table><tr><th>Run</th><th>Capture</th><th>FPS</th><th>1% low</th><th>0.1% low</th><th>Worst ms</th><th>Loss %</th><th>Save ms</th><th>Save FPS</th><th>CPU / GPU / RAM / VRAM</th></tr>
{{range .Runs}}<tr><td>{{.Round}}</td><td>{{.Mode}}{{if .CapturePath}}<br><small>{{.CapturePath}}</small>{{end}}</td>{{if .Failure}}<td colspan="8"><em>{{.Failure}}</em></td>{{else}}
<td><meter min="0" max="150" value="{{printf "%.2f" (remain .LossPct)}}"></meter> {{printf "%.1f" .Main.FPS}}</td>
<td>{{printf "%.1f" .Main.Low1}}</td><td>{{printf "%.1f" .Main.Low01}}</td><td>{{printf "%.1f" .Main.MaxMS}}</td>
<td>{{printf "%.2f" .LossPct}}</td>{{if .SaveMS}}<td>{{printf "%.0f" .SaveMS}}</td><td>{{printf "%.1f" .SaveWindow.FPS}}</td>{{else}}<td>—</td><td>{{printf "%.1f" .SaveWindow.FPS}}</td>{{end}}<td>{{.Load}}{{if .EncoderLoad}}<br><small>FFmpeg {{.EncoderLoad}}</small>{{end}}</td>{{end}}</tr>{{end}}</table>
<p>Bars show FPS relative to the same round with recording off. Negative loss means a faster run. Lows use the slowest fraction of frame intervals. Small samples make 0.1% lows noisy.</p>
<small>Windowed Present calls, 6 s warmup. Save FPS covers the following 3 seconds, with no save in the Off run. H.264 at 4, 8 or 12 Mbps. Load shows system CPU, busiest GPU engine, used physical memory and total dedicated GPU memory across adapters. FFmpeg shows capture process CPU as a share of total capacity and its busiest GPU engine. A dash means unavailable. This measures the synthetic scene on this machine. Display sync, other software and heat may affect results.</small>`

func (r *report) compare(old report) {
	if old.Previous == "" {
		return
	}
	for _, m := range []string{"NVENC 720p30", "AMF 720p30", "NVENC 1080p60", "AMF 1080p60", "NVENC 720p60", "AMF 720p60", "NVENC 1080p30", "AMF 1080p30"} {
		losses := func(rep report) []float64 {
			var x []float64
			for _, v := range rep.Runs {
				if v.Mode == m && v.Failure == "" && v.Main.FPS > 0 {
					x = append(x, v.LossPct)
				}
			}
			return x
		}
		a, b := losses(old), losses(*r)
		if len(a) == 3 && len(b) == 3 {
			if r.Previous == "" {
				r.Previous = old.Previous
				r.Advice = append(r.Advice, "Median FPS loss compared with "+old.Previous+" (lower is better)")
			}
			r.Advice = append(r.Advice, fmt.Sprintf("%s · %.2f%% → %.2f%%", m, median(a), median(b)))
		}
	}
}
