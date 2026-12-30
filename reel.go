package main

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"sync"
)

// A reel is a whole clip as small pictures, a second or two apart. It fits in
// memory, so moving through a clip never waits for a decoder.

const (
	reelWide, reelTall = 320, 180
	reelBytes          = reelWide * reelTall * 2 // 16-bit color.
	reelMost           = 90                      // About 10 MB.
	reelLimit          = 3                       // Clips kept.
)

type reel struct {
	key    thumbnailKey
	length float64
	count  int
	stop   context.CancelFunc
	done   chan struct{} // Closed when the file is free again.

	mu    sync.Mutex
	shots [][]byte
	ended bool // Read to the end, not stopped halfway.
}

func reelCount(length float64) int { return min(max(int(length+0.5), 12), reelMost) }

// Only key frames are decoded. PlayItBack writes one every second.
func reelArgs(path string, length float64, count int) []string {
	return []string{"-nostdin", "-v", "error", "-threads", "2", "-discard", "nokey", "-skip_frame", "nokey", "-i", path, "-map", "0:v:0", "-an",
		"-vf", fmt.Sprintf("fps=%d/%s:start_time=0,scale=%d:%d:force_original_aspect_ratio=decrease:flags=fast_bilinear,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black", count, seconds(length), reelWide, reelTall, reelWide, reelTall),
		"-frames:v", fmt.Sprint(count), "-pix_fmt", "rgb565le", "-f", "rawvideo", "pipe:1"}
}

// readReel decodes in the background. changed runs after each new picture.
func readReel(key thumbnailKey, length float64, command func(context.Context, ...string) *exec.Cmd, changed func()) *reel {
	ctx, cancel := context.WithCancel(context.Background())
	r := &reel{key: key, length: length, count: reelCount(length), stop: cancel, done: make(chan struct{})}
	go func() {
		defer changed()
		defer close(r.done)
		defer cancel()
		if length <= 0 { // Trimmed copies do not have their length on file.
			text, _ := command(ctx, "-nostdin", "-hide_banner", "-i", key.path).CombinedOutput()
			facts, err := readFacts(string(text))
			if err != nil {
				return
			}
			length = facts.seconds
			r.mu.Lock()
			r.length, r.count = length, reelCount(length)
			r.mu.Unlock()
		}
		c := command(ctx, reelArgs(key.path, length, r.count)...)
		pipe, err := c.StdoutPipe()
		if err == nil {
			err = c.Start()
		}
		if err == nil {
			for {
				shot := make([]byte, reelBytes)
				if _, err := io.ReadFull(pipe, shot); err != nil {
					break
				}
				r.mu.Lock()
				r.shots = append(r.shots, shot)
				r.mu.Unlock()
				changed()
			}
			c.Wait()
			r.mu.Lock()
			r.ended = ctx.Err() == nil
			r.mu.Unlock()
		}
	}()
	return r
}

// at finds the picture for a time, or -1 while it is still being read.
func (r *reel) at(t float64) int {
	if r == nil {
		return -1
	}
	r.mu.Lock()
	length := r.length
	r.mu.Unlock()
	if length <= 0 {
		return -1
	}
	return r.share(t / length)
}

// share does the same for a part of the whole clip, from 0 to 1.
func (r *reel) share(part float64) int {
	if r == nil {
		return -1
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	i := min(max(int(part*float64(r.count)+0.5), 0), r.count-1)
	if i < len(r.shots) {
		return i
	}
	select {
	case <-r.done: // The last key frame can come well before the end.
		return len(r.shots) - 1
	default:
		return -1
	}
}

// draw writes one picture into p, smoothly enlarged.
func (r *reel) draw(i int, p *picture) {
	r.mu.Lock()
	src := r.shots[i]
	r.mu.Unlock()
	type step struct{ at, part int }
	steps := make([]step, p.w)
	for x := range steps {
		v := max((2*x+1)*reelWide*128/p.w-128, 0)
		steps[x] = step{min(v>>8, reelWide-2), 0}
		steps[x].part = min(v-steps[x].at<<8, 256)
	}
	var work sync.WaitGroup
	parts := min(runtime.NumCPU(), 4)
	for n := 0; n < parts; n++ {
		work.Add(1)
		go func() {
			defer work.Done()
			var lines [2][reelWide][3]int
			have := -1
			load := func(l *[reelWide][3]int, row int) {
				b := src[row*reelWide*2:]
				for x := range l {
					v := int(b[x*2]) | int(b[x*2+1])<<8
					l[x] = [3]int{(v & 31) * 527 >> 6, (v >> 5 & 63) * 259 >> 6, (v >> 11) * 527 >> 6}
				}
			}
			for y := p.h * n / parts; y < p.h*(n+1)/parts; y++ {
				v := max((2*y+1)*reelTall*128/p.h-128, 0)
				row := min(v>>8, reelTall-2)
				part := min(v-row<<8, 256)
				if row != have {
					load(&lines[0], row)
					load(&lines[1], row+1)
					have = row
				}
				out := p.pix[y*p.w*4 : (y+1)*p.w*4]
				for x, s := range steps {
					a, b, c, d := &lines[0][s.at], &lines[0][s.at+1], &lines[1][s.at], &lines[1][s.at+1]
					for k := 0; k < 3; k++ {
						top := a[k]*(256-s.part) + b[k]*s.part
						low := c[k]*(256-s.part) + d[k]*s.part
						out[x*4+k] = byte((top*(256-part) + low*part) >> 16)
					}
					out[x*4+3] = 255
				}
			}
		}()
	}
	work.Wait()
}

func (r *reel) free() {
	if r != nil {
		r.stop()
		<-r.done
	}
}

// reels keeps the clips looked at most recently.
type reels struct{ list []*reel }

func (c *reels) get(key thumbnailKey) *reel {
	for i, r := range c.list {
		if r.key == key {
			copy(c.list[1:i+1], c.list[:i])
			c.list[0] = r
			return r
		}
	}
	return nil
}
func (c *reels) add(r *reel) {
	for _, old := range c.list {
		old.stop() // One at a time. A stopped reel is read again when needed.
	}
	keep := []*reel{r}
	for _, old := range c.list {
		if len(keep) < reelLimit && old.whole() {
			keep = append(keep, old)
		}
	}
	c.list = keep
}

func (r *reel) whole() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ended
}

// abort frees every file, so clips can be moved.
func (c *reels) abort() {
	keep := c.list[:0]
	for _, r := range c.list {
		r.free()
		if r.whole() {
			keep = append(keep, r)
		}
	}
	c.list = keep
}
