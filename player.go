package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The clip player. The app's own FFmpeg decodes in a separate process, so a bad
// file or decoder can end playback but never the window.

var manyCores = runtime.NumCPU() >= 6 // 60 FPS playback costs more, so small PCs get 30.

type clipFacts struct {
	seconds float64
	fps     float64
	tracks  int // Audio tracks.
}

var factTime = regexp.MustCompile(`Duration: (\d+):(\d\d):(\d\d(?:\.\d+)?)`)
var factRate = regexp.MustCompile(`([\d.]+) fps`)

// readFacts parses what FFmpeg prints about an input.
func readFacts(text string) (clipFacts, error) {
	var f clipFacts
	m := factTime.FindStringSubmatch(text)
	if m == nil || !strings.Contains(text, "Video:") {
		return f, fmt.Errorf("This clip is damaged or incomplete.")
	}
	h, _ := strconv.ParseFloat(m[1], 64)
	n, _ := strconv.ParseFloat(m[2], 64)
	s, _ := strconv.ParseFloat(m[3], 64)
	f.seconds = h*3600 + n*60 + s
	f.tracks = strings.Count(text, "Audio:")
	if r := factRate.FindStringSubmatch(text); r != nil {
		f.fps, _ = strconv.ParseFloat(r[1], 64)
	}
	if f.seconds <= 0 {
		return f, fmt.Errorf("This clip is empty.")
	}
	return f, nil
}

func seconds(v float64) string { return strconv.FormatFloat(v, 'f', 3, 64) }

func pictureArgs(path string, from float64, w, h, fps int) []string {
	scaler := "bicubic"
	if !manyCores {
		scaler = "bilinear" // A quarter less work, and hard to tell apart in motion.
	}
	return []string{"-nostdin", "-v", "error", "-ss", seconds(from), "-i", path, "-map", "0:v:0", "-an",
		"-vf", fmt.Sprintf("fps=%d,scale=trunc(iw*sar/2)*2:ih,setsar=1,scale=%d:%d:force_original_aspect_ratio=decrease:flags=%s,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", fps, w, h, scaler, w, h),
		"-pix_fmt", "bgra", "-f", "rawvideo", "pipe:1"}
}

const soundRate, soundChunk = 48000, 48000 / 25 * 4 // 40 ms of 16-bit stereo.

// Silence fills any gap at the end, so the sound clock runs for the whole clip.
func soundArgs(path string, from, length float64, track int) []string {
	return []string{"-nostdin", "-v", "error", "-ss", seconds(from), "-i", path, "-map", fmt.Sprintf("0:a:%d", track), "-vn",
		"-af", "aresample=48000:async=1:first_pts=0,apad", "-t", seconds(length), "-ac", "2", "-f", "s16le", "pipe:1"}
}

// speaker is the sound device. Its position is the clock the picture follows.
type speaker interface {
	write([]byte) bool // Blocks until there is room. False ends the sound.
	played() float64
	pause(bool)
	close() // Safe to call more than once, from any goroutine.
}

// watch is the clock for clips without sound.
type watch struct {
	sync.Mutex
	total   time.Duration
	since   time.Time
	running bool
}

func (w *watch) run(on bool) {
	w.Lock()
	defer w.Unlock()
	if w.running == on {
		return
	}
	if on {
		w.since = time.Now()
	} else {
		w.total += time.Since(w.since)
	}
	w.running = on
}
func (w *watch) seconds() float64 {
	w.Lock()
	defer w.Unlock()
	t := w.total
	if w.running {
		t += time.Since(w.since)
	}
	return t.Seconds()
}

type playState int

const (
	playIdle playState = iota
	playOpening
	playReady
	playEnded
	playFailed
)

type player struct {
	command func(context.Context, ...string) *exec.Cmd
	sound   func() (speaker, error)
	notify  func() // A new picture is ready. Called from another goroutine.

	mu     sync.Mutex
	state  playState
	err    error
	path   string
	facts  clipFacts
	w, h   int
	track  int
	volume int
	muted  bool
	paused bool
	from   float64 // Where the current run starts.
	frame  []byte
	size   [2]int
	run    *playRun

	left    sync.WaitGroup // Earlier runs that are still closing.
	opening sync.Mutex     // Sound devices open one at a time.
}
type playRun struct {
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup
	shown  chan struct{} // Closed at the first picture, so sound never starts early.
	tuned  chan struct{} // Closed once the sound device is open, or there is none.
	out    speaker

	mu     sync.Mutex
	clock  watch // Runs without sound, or after the sound device stops responding.
	silent bool
	paused bool
	base   float64
	moved  time.Time
}

func newRun() *playRun {
	ctx, cancel := context.WithCancel(context.Background())
	return &playRun{ctx: ctx, cancel: cancel, shown: make(chan struct{}), tuned: make(chan struct{}), silent: true}
}

const soundPatience = 2 * time.Second

func (r *playRun) elapsed() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.silent {
		return r.base + r.clock.seconds()
	}
	now := time.Now()
	if t := r.out.played(); t > r.base {
		r.base, r.moved = t, now
	} else if r.paused || r.moved.IsZero() {
		r.moved = now
	} else if now.Sub(r.moved) > soundPatience { // Unplugged headphones must not freeze the picture.
		r.silent = true
		r.clock.run(true)
	}
	return r.base
}
func (r *playRun) pause(on bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.paused, r.moved = on, time.Now()
	if r.out != nil {
		r.out.pause(on)
	}
	if r.silent {
		r.clock.run(!on)
	}
}

func (p *player) active() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.state != playIdle }
func (p *player) ready() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state == playReady || p.state == playEnded
}

// status is a consistent view for the window.
func (p *player) status() (state playState, paused bool, at, length float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state, p.paused, p.position(), p.facts.seconds
}
func (p *player) position() float64 {
	if p.state == playEnded {
		return p.facts.seconds
	}
	at := p.from
	if p.run != nil {
		at += p.run.elapsed()
	}
	return min(max(at, 0), p.facts.seconds)
}

// drop ends the current run without waiting for it, so a jump never holds up the window.
func (p *player) drop() {
	p.mu.Lock()
	r := p.run
	p.run = nil
	p.mu.Unlock()
	if r != nil {
		r.cancel()
		p.left.Add(1)
		go func() {
			r.work.Wait()
			p.left.Done()
		}()
	}
}

// stop also waits, so the file can be moved or deleted.
func (p *player) stop() {
	p.drop()
	p.left.Wait()
}
func (p *player) close() {
	p.stop()
	p.mu.Lock()
	p.state, p.frame, p.path, p.facts, p.from, p.paused, p.track = playIdle, nil, "", clipFacts{}, 0, false, 0
	p.mu.Unlock()
}

// open starts a clip. Reading its details takes a moment, so it happens in the background.
func (p *player) open(path string, w, h int) {
	p.close()
	r := newRun()
	p.mu.Lock()
	p.state, p.path, p.w, p.h, p.err, p.run = playOpening, path, w, h, nil, r
	p.mu.Unlock()
	r.work.Add(1)
	go func() {
		defer r.work.Done()
		limit, done := context.WithTimeout(r.ctx, 10*time.Second)
		defer done()
		text, _ := p.command(limit, "-nostdin", "-hide_banner", "-i", path).CombinedOutput() // Always exits with an error: no output file.
		facts, err := readFacts(string(text))
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.run != r {
			return
		}
		if err != nil {
			p.state, p.err = playFailed, err
			go p.notify()
			return
		}
		p.facts = facts
		p.begin(r)
	}()
}

// begin starts decoding at p.from. The caller holds the lock.
func (p *player) begin(r *playRun) {
	fps := 30
	if p.facts.fps >= 50 && manyCores {
		fps = 60
	}
	video := p.command(r.ctx, pictureArgs(p.path, p.from, p.w, p.h, fps)...)
	if p.facts.tracks > 0 {
		audio := p.command(r.ctx, soundArgs(p.path, p.from, p.facts.seconds-p.from+0.2, min(p.track, p.facts.tracks-1))...)
		r.work.Add(1)
		go p.hear(r, audio)
	} else {
		close(r.tuned)
	}
	r.work.Add(1)
	go p.watchPicture(r, video, p.w, p.h, fps)
}

func (p *player) hear(r *playRun, c *exec.Cmd) {
	defer r.work.Done()
	pipe, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	silent := err != nil
	if !silent {
		defer c.Wait()
		defer r.cancelOnExit(c)
	}
	p.opening.Lock()
	var out speaker
	if err = r.ctx.Err(); err == nil {
		out, err = p.sound()
	}
	p.opening.Unlock()
	if err == nil {
		r.mu.Lock()
		r.out, r.silent = out, false
		r.mu.Unlock()
		context.AfterFunc(r.ctx, out.close) // Frees a write that is waiting while paused.
		defer out.close()
	}
	close(r.tuned)
	if err != nil {
		return
	}
	select {
	case <-r.shown:
	case <-r.ctx.Done():
		return
	}
	chunk := make([]byte, soundChunk)
	for r.ctx.Err() == nil {
		if !silent {
			if _, err := io.ReadFull(pipe, chunk); err != nil {
				silent = true
			}
		}
		if silent { // Keep the clock running if the sound ends early.
			clear(chunk)
		}
		p.mu.Lock()
		level := p.volume
		if p.muted {
			level = 0
		}
		p.mu.Unlock()
		scaleSound(chunk, level)
		if !out.write(chunk) {
			return
		}
	}
}

// cancelOnExit makes sure Wait cannot hang on a process that is still writing.
func (r *playRun) cancelOnExit(c *exec.Cmd) {
	if c.Process != nil {
		c.Process.Kill()
	}
}

func scaleSound(b []byte, level int) {
	if level >= 100 {
		return
	}
	for i := 0; i+1 < len(b); i += 2 {
		v := int(int16(uint16(b[i])|uint16(b[i+1])<<8)) * level / 100
		b[i], b[i+1] = byte(v), byte(v>>8)
	}
}

func (p *player) watchPicture(r *playRun, c *exec.Cmd, w, h, fps int) {
	defer r.work.Done()
	fail := func(err error) {
		p.mu.Lock()
		if p.run == r && r.ctx.Err() == nil {
			p.state, p.err = playFailed, err
			r.cancel()
		}
		p.mu.Unlock()
		p.notify()
	}
	pipe, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		fail(fmt.Errorf("The player could not start."))
		return
	}
	defer c.Wait()
	defer r.cancelOnExit(c)
	spare := make([]byte, w*h*4)
	for n := 0; r.ctx.Err() == nil; n++ {
		if _, err := io.ReadFull(pipe, spare); err != nil {
			if n == 0 {
				fail(fmt.Errorf("This clip has no readable video here."))
				return
			}
			break
		}
		due := float64(n) / float64(fps)
		if n > 0 {
			for r.ctx.Err() == nil && r.elapsed() < due {
				time.Sleep(3 * time.Millisecond)
			}
			if r.elapsed() > due+0.12 && n%8 != 0 { // Behind: skip ahead, but keep moving.
				continue
			}
		}
		p.mu.Lock()
		if p.run != r {
			p.mu.Unlock()
			return
		}
		if n == 0 {
			p.mu.Unlock()
			select {
			case <-r.tuned:
			case <-r.ctx.Done():
			}
			p.mu.Lock()
			if p.run != r {
				p.mu.Unlock()
				return
			}
			p.state = playReady
			r.pause(p.paused)
			close(r.shown)
		}
		p.frame, spare = spare, p.frame
		p.size = [2]int{w, h}
		if len(spare) != w*h*4 {
			spare = make([]byte, w*h*4)
		}
		p.mu.Unlock()
		p.notify()
	}
	for r.ctx.Err() == nil {
		p.mu.Lock()
		if p.run == r && p.from+r.elapsed() >= p.facts.seconds-0.05 {
			p.state, p.paused = playEnded, true
			p.mu.Unlock()
			r.cancel()
			p.notify()
			return
		}
		p.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
}

func (p *player) restart(at float64) {
	p.mu.Lock()
	ok := p.state == playReady || p.state == playEnded
	p.mu.Unlock()
	if !ok {
		return
	}
	p.drop()
	r := newRun()
	p.mu.Lock()
	p.frame = nil // The old place must not show again.
	// The last picture of a clip starts a little before its end.
	p.from, p.state, p.run = min(max(at, 0), max(p.facts.seconds-0.15, 0)), playReady, r
	p.begin(r)
	p.mu.Unlock()
}
func (p *player) seek(at float64) { p.restart(at) }
func (p *player) resize(w, h int) {
	_, _, at, _ := p.status()
	p.mu.Lock()
	p.w, p.h = w, h
	p.mu.Unlock()
	p.restart(at)
}
func (p *player) useTrack(n int) {
	_, _, at, _ := p.status()
	p.mu.Lock()
	p.track = n
	p.mu.Unlock()
	p.restart(at)
}
func (p *player) pause(on bool) {
	p.mu.Lock()
	ended := p.state == playEnded
	p.paused = on
	if r := p.run; r != nil && !ended {
		if p.state == playReady {
			r.pause(on)
		}
	}
	p.mu.Unlock()
	if ended && !on {
		p.restart(0)
	}
}
func (p *player) level(volume int, muted bool) {
	p.mu.Lock()
	p.volume, p.muted = volume, muted
	p.mu.Unlock()
}
func (p *player) failure() error { p.mu.Lock(); defer p.mu.Unlock(); return p.err }

// look hands the latest picture to draw without copying it.
func (p *player) look(draw func(pix []byte, w, h int)) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.frame == nil || p.size[0] == 0 {
		return false
	}
	draw(p.frame, p.size[0], p.size[1])
	return true
}
