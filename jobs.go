package main

import (
	"fmt"
	"os/exec"
	"strconv"
	"time"
)

type saveJob struct {
	name  string
	write func() error
}
type saveResult struct {
	name    string
	err     error
	elapsed time.Duration
}

func saveWorker(in <-chan saveJob, out chan<- saveResult) {
	for j := range in {
		start := time.Now()
		err := j.write()
		out <- saveResult{j.name, err, time.Since(start)}
	}
}
func (r *ring) stats() (int, int, int64, time.Time) {
	r.Lock()
	defer r.Unlock()
	return len(r.chunks), r.size, r.completed, r.last
}
func (r *ring) captureArgs(cfg settings, h uintptr, origin time.Time) []string {
	a := cfg.args(h, origin)
	_, _, n, _ := r.stats()
	return append(a[:len(a)-1], "-muxdelay", "0", "-pes_payload_size", "0", "-mpegts_flags", "+initial_discontinuity", "-output_ts_offset", strconv.FormatInt(n, 10), "pipe:1")
}
func (r *ring) job(name, path string, command func(...string) *exec.Cmd) saveJob {
	return saveJob{name, r.snapshot(path, command)}
}
func (r *ring) summary() string {
	n, size, _, _ := r.stats()
	return fmt.Sprintf("%ds buffered · %.1f MB", n, float64(size)/1e6)
}

const testSeconds = 10

type clipTest struct {
	deadline time.Time
	history *ring
	start int64
}

func (t *clipTest) progress(r *ring) int {
	_, _, n, _ := r.stats()
	if t.history == nil {
		t.history, t.start = r, n
	}
	if r != t.history { return -1 }
	return int(n-t.start)
}
