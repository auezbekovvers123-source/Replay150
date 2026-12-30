//go:build benchmark

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var ff = filepath.Join(os.Getenv("LOCALAPPDATA"), "Replay150", "ffmpeg.exe")

func message(s string, flags uintptr) uintptr {
	ret, _, _ := ui.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(s))), uintptr(unsafe.Pointer(wide("PlayItBack Benchmark"))), flags)
	return ret
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func command(args ...string) *exec.Cmd {
	c := exec.Command(ff, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x4000}
	return c
}
func frames(d time.Duration) []float64 {
	a := make([]float64, 0, int(d/time.Second)*650)
	start := time.Now()
	last := start
	for last.Sub(start) < d {
		draw(last.Sub(start).Milliseconds())
		now := time.Now()
		a = append(a, float64(now.Sub(last))/1e6)
		last = now
	}
	return a
}

var full bool
var getPID = ui.NewProc("GetWindowThreadProcessId")
var modes = []string{"Off", "NVENC 720p30", "AMF 720p30", "NVENC 1080p60", "AMF 1080p60", "NVENC 720p60", "AMF 720p60", "NVENC 1080p30", "AMF 1080p30"}

var cpuConvert, direct [9]bool

func run(round, id int, dir string) (v result) {
	v.Round = round
	v.Mode = modes[id]
	title := fmt.Sprintf("PlayItBack    /    Round %d of 3    /    %s    /    Esc to stop", round, v.Mode)
	if round == 0 {
		title = "Checking capture   /   " + v.Mode
	}
	ui.NewProc("SetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(wide(title))))
	r := &ring{seconds: 150}
	var log bytes.Buffer
	var done chan error
	var pid int
	muted := make(chan bool, 2)
	if id != 0 {
		cfg := defaults
		if !full {
			cfg.AudioKbps = 0
		}
		cfg.Encoder = (id - 1) % 2
		v.CapturePath = "D3D11 to NVENC"
		if cfg.Encoder == radeon {
			v.CapturePath = "D3D11 NV12 to AMF"
			if direct[id] {
				cfg.Encoder = directAMF
				v.CapturePath = "D3D11 to AMF"
			}
		}
		if cpuConvert[id] {
			v.CapturePath = "CPU conversion to AMF"
			cfg.Encoder = compatibility
		}
		if id == 3 || id == 4 {
			cfg.Height, cfg.FPS, cfg.Mbps = 1080, 60, 12
		}
		if id == 5 || id == 6 {
			cfg.FPS, cfg.Mbps = 60, 8
		}
		if id > 6 {
			cfg.Height, cfg.Mbps = 1080, 8
		}
		r.chunkBytes = cfg.bytesPerSecond() * 9 / 8
		start, origin := time.Now(), qpcNow()
		c := command(r.captureArgs(cfg, hwnd, start)...)
		var in io.WriteCloser
		if full {
			var err error
			in, err = c.StdinPipe()
			must(err)
		}
		c.Stderr = &log
		out, e := c.StdoutPipe()
		if e != nil {
			v.Failure = e.Error()
			return
		}
		if e = c.Start(); e != nil {
			v.Failure = e.Error()
			return
		}
		if full {
			go feedAudio(in, muted, hwnd, cfg, &peakMeter{}, start, origin)
		}
		pid = c.Process.Pid
		if handle, err := syscall.OpenProcess(0x200, false, uint32(c.Process.Pid)); err == nil {
			syscall.NewLazyDLL("kernel32.dll").NewProc("SetPriorityClass").Call(uintptr(handle), 0x4000)
			syscall.CloseHandle(handle)
		}
		done = make(chan error, 1)
		go func() { r.read(out); out.Close(); done <- c.Wait(); close(done) }()
		defer func() { c.Process.Kill(); <-done }()
	}
	frames(6 * time.Second)
	if id != 0 {
		select {
		case <-done:
			v.Failure = fmt.Sprintf("Encoder stopped. %.600s", log.String())
			return
		default:
		}
	}
	select {
	case <-muted:
		v.Failure = "Desktop audio unavailable"
		return
	default:
	}
	if round == 0 {
		if err := r.motionCheck(command); err != nil {
			v.Failure = "Capture check failed. " + err.Error()
		}
		return
	}
	_, _, before, _ := r.stats()
	duration := 15
	if full {
		duration = 150
	}
	stopLoad := sampleLoad(pid)
	samples := frames(time.Duration(duration) * time.Second)
	v.Load, v.EncoderLoad = stopLoad()
	buffered, _, after, last := r.stats()
	v.RecordedSeconds = after - before
	if id == 0 {
		v.SaveWindow = measure(frames(3 * time.Second))
		v.Main = measure(samples)
		return
	}
	if before < 1 || v.RecordedSeconds < int64(duration-1) || v.RecordedSeconds > int64(duration+1) || (full && buffered < 150) || time.Since(last) > 2*time.Second {
		v.Failure = "Recording stalled or missed the target duration"
		return
	}
	select {
	case <-muted:
		v.Failure = "Desktop audio unavailable"
		return
	default:
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	save := r.snapshot(filepath.Join(dir, fmt.Sprintf("%d-%d.mp4", round, id)), func(a ...string) *exec.Cmd {
		c := exec.CommandContext(ctx, ff, a...)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x4000}
		return c
	})
	type outcome struct {
		err error
		ms  float64
	}
	wait := make(chan outcome, 1)
	t := time.Now()
	go func() { e := save(); wait <- outcome{e, float64(time.Since(t)) / 1e6} }()
	window := frames(3 * time.Second)
	var saved outcome
	for {
		select {
		case saved = <-wait:
			goto finished
		default:
			draw(time.Since(t).Milliseconds())
		}
	}
finished:
	if saved.err != nil {
		v.Failure = "Save failed. " + saved.err.Error()
		return
	}
	select {
	case <-done:
		v.Failure = "Capture ended during save"
		return
	default:
	}
	if full {
		file := filepath.Join(dir, fmt.Sprintf("%d-%d.mp4", round, id))
		check := command("-v", "error", "-i", file, "-map", "0:a:0", "-frames:a", "1", "-f", "s16le", "pipe:1")
		if pcm, err := check.Output(); err != nil || len(pcm) == 0 {
			v.Failure = "Missing saved audio"
			return
		}
	}
	if err := r.motionCheck(command); err != nil {
		v.Failure = err.Error()
		return
	}
	v.SaveMS = saved.ms
	v.Main = measure(samples)
	v.SaveWindow = measure(window)
	return
}
func main() {
	runtime.LockOSThread()
	defer func() {
		if e := recover(); e != nil {
			message(fmt.Sprint(e), 48)
		}
	}()
	if _, e := os.Stat(ff); e != nil {
		panic("Install PlayItBack first. The benchmark uses its bundled FFmpeg.")
	}
	h, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("OpenMutexW").Call(0x100000, 0, uintptr(unsafe.Pointer(wide("Local\\Replay150Solo"))))
	if h != 0 {
		panic("Quit PlayItBack from the tray first to keep the baseline clean.")
	}
	choice := message("Run the full test with desktop audio?\n\nYes   Full 150-second replays, about 72 minutes. Includes calls and notifications. No microphone.\nNo   Quick video-only test, about 11 minutes.\nCancel   Exit.\n\nPlug in, close other recorders and keep the tunnel focused. Esc stops the test. Temporary clips are removed on exit. Reports stay in Videos.", 0x123)
	if choice != 6 && choice != 7 {
		return
	}
	full = choice == 6
	root := filepath.Join(os.Getenv("USERPROFILE"), "Videos", "Replay150 Benchmarks")
	must(os.MkdirAll(root, 0755))
	dir, e := os.MkdirTemp(root, "work-")
	must(e)
	defer os.RemoveAll(dir)
	graphics()
	rep := report{Renderer: renderer, GPUs: adapters, Full: full}
	previous := priorReport(root, rep)
	var failed [9]string
	valid := 0
	for _, id := range []int{1, 2, 3, 4, 5, 6, 7, 8} {
		v := run(0, id, dir)
		if v.Failure != "" && id%2 == 0 {
			rep.Probes = append(rep.Probes, v.Mode+" · "+v.CapturePath+" · "+v.Failure)
			direct[id] = true
			v = run(0, id, dir)
		}
		if v.Failure != "" && id%2 == 0 {
			rep.Probes = append(rep.Probes, v.Mode+" · "+v.CapturePath+" · "+v.Failure)
			cpuConvert[id] = true
			v = run(0, id, dir)
		}
		failed[id] = v.Failure
		if v.Failure == "" {
			valid++
		}
	}
	rep.AMDCPUConversion = []bool{cpuConvert[2], cpuConvert[4], cpuConvert[6], cpuConvert[8]}
	if valid == 0 {
		for i := 1; i <= 8; i++ {
			rep.Runs = append(rep.Runs, result{Mode: modes[i], Failure: failed[i]})
		}
	} else {
		for round, order := range [][]int{{0, 1, 2, 3, 4, 5, 6, 7, 8}, {0, 8, 7, 6, 5, 4, 3, 2, 1}, {0, 2, 1, 4, 3, 6, 5, 8, 7}} {
			var baseline float64
			for _, id := range order {
				if failed[id] != "" {
					rep.Runs = append(rep.Runs, result{Round: round + 1, Mode: modes[id], Failure: failed[id]})
					continue
				}
				v := run(round+1, id, dir)
				if id == 0 {
					baseline = v.Main.FPS
				}
				if v.Failure == "" {
					v.LossPct = 100 * (1 - v.Main.FPS/baseline)
				}
				rep.Runs = append(rep.Runs, v)
			}
		}
	}
	ui.NewProc("DestroyWindow").Call(hwnd)
	rep.recommend()
	rep.compare(previous)
	name := filepath.Join(root, time.Now().Format("2006-01-02 15-04-05"))
	data, e := json.MarshalIndent(rep, "", "  ")
	must(e)
	must(os.WriteFile(name+".json", data, 0600))
	var buf bytes.Buffer
	tpl, e := template.New("report").Funcs(template.FuncMap{"remain": func(x float64) float64 { return 100 - x }}).Parse(reportPage)
	must(e)
	must(tpl.Execute(&buf, rep))
	must(os.WriteFile(name+".html", buf.Bytes(), 0600))
	must(exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), name+".html").Start())
}

func priorReport(root string, current report) report {
	paths, _ := filepath.Glob(filepath.Join(root, "*.json"))
	for i := len(paths) - 1; i >= 0 && i >= len(paths)-20; i-- {
		st, e := os.Stat(paths[i])
		if e != nil || st.Size() > 1<<20 {
			continue
		}
		b, e := os.ReadFile(paths[i])
		var prev report
		if e == nil && json.Unmarshal(b, &prev) == nil && prev.Renderer == current.Renderer && prev.Full == current.Full && len(prev.Runs) >= 15 {
			prev.Previous = filepath.Base(paths[i])
			return prev
		}
	}
	return report{}
}
