package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"io"
	"sync"
	"time"
)

const (
	audioReserve = 150 * time.Millisecond
	blockFrames = 480
	blockBytes = blockFrames * 4
)

// Each device fills its own time-indexed stereo buffer. The consumer reads
// both on one clock. A gap stays on the missing track, never in the other.
type trackClock struct {
	sync.Mutex
	data [100 * blockBytes]byte
	read, next int64
	anchored, online bool
}

func (t *trackClock) connected(on bool) {
	t.Lock()
	t.online, t.anchored = on, false
	t.Unlock()
}

// Keep consecutive packets contiguous when Windows marks their clock invalid.
// Bound extrapolation to the audio reserve so a real gap can resynchronize.
func (t *trackClock) estimate(now, frames int64, reset bool) int64 {
	t.Lock()
	defer t.Unlock()
	at := now - frames
	const reserve = int64(audioReserve / time.Millisecond) * 48
	if !reset && t.anchored && t.next >= t.read && t.next >= at-reserve && t.next <= at+reserve {
		return t.next
	}
	return at
}

// Correct small clock errors by interpolating at most one frame per
// packet. A true discontinuity starts a new span at its QPC timestamp.
func (t *trackClock) put(at int64, pcm []byte, reset bool) {
	n := len(pcm)/4
	if n == 0 { return }
	t.Lock()
	defer t.Unlock()
	out := n
	delta := at - t.next
	if t.anchored && !reset && delta > -240 && delta < 240 && n >= 64 {
		at = t.next
		if delta > 2 { out++ }
		if delta < -2 { out-- }
	}
	end := at + int64(out)
	if end <= t.read || end > t.read + int64(len(t.data)/4) { return }
	t.next, t.anchored = end, true
	start := 0
	if at < t.read { start = int(t.read-at) }
	if n == out {
		i := int((at+int64(start))%int64(len(t.data)/4))*4
		src := pcm[start*4:]
		k := copy(t.data[i:], src)
		copy(t.data[:], src[k:])
		return
	}
	for j := start; j < out; j++ {
		pos := j*(n-1)
		a, frac := pos/(out-1), pos%(out-1)
		b := a+1
		if b >= n { b = a }
		dest := int((at+int64(j))%int64(len(t.data)/4))*4
		for ch := 0; ch < 4; ch += 2 {
			x := int(int16(binary.LittleEndian.Uint16(pcm[4*a+ch:])))
			y := int(int16(binary.LittleEndian.Uint16(pcm[4*b+ch:])))
			binary.LittleEndian.PutUint16(t.data[dest+ch:], uint16(x+(y-x)*frac/(out-1)))
		}
	}
}

func (t *trackClock) take(dst []byte) bool {
	t.Lock()
	defer t.Unlock()
	i := int((t.read/blockFrames)%100)*blockBytes
	src := t.data[i:i+blockBytes]
	copy(dst, src)
	for k := range src { src[k] = 0 }
	t.read += blockFrames
	return t.online
}

func mixBlock(dst, a, b []byte) {
	for i := 0; i < len(a); i += 4 {
		copy(dst[2*i:], a[i:i+4])
		copy(dst[2*i+4:], b[i:i+4])
	}
}

func dueBlocks(elapsed time.Duration, sent int64) int64 {
	if elapsed < audioReserve { return 0 }
	return int64((elapsed-audioReserve)/(10*time.Millisecond))-sent
}

// How far the encoder may fall behind before a restart is worth it. Starting
// FFmpeg and its GPU capture can take seconds on a busy PC, and a loading game
// can hold it up later. Sound waits here meanwhile and stays in step, because
// its timing comes from the sample count.
const audioPatience = 15 * time.Second
const maxQueued = int64(audioPatience / (10 * time.Millisecond))

// Sound is moved a few blocks at a time. Every trip wakes this process and
// FFmpeg, and each wake can take a moment from the game. Both steps together
// stay well inside the reserve.
const (
	audioPoll = 20 * time.Millisecond // Reading from Windows, which keeps 200 ms.
	audioFeed = 40 * time.Millisecond // Writing to FFmpeg, which reads 40 ms at once.
)

type pcmQueue struct {
	mu     sync.Mutex
	more   *sync.Cond
	blocks [][]byte
	held   int // Bytes waiting.
	most   int
	closed bool
	failed error
	done   chan struct{}
}

func newPCMQueue(dst io.WriteCloser) *pcmQueue {
	q := &pcmQueue{done: make(chan struct{}), most: int(maxQueued) * blockBytes}
	q.more = sync.NewCond(&q.mu)
	go func() {
		defer close(q.done)
		defer dst.Close()
		for {
			q.mu.Lock()
			for len(q.blocks) == 0 && !q.closed {
				q.more.Wait()
			}
			if len(q.blocks) == 0 {
				q.mu.Unlock()
				return
			}
			b := q.blocks[0]
			q.blocks[0] = nil
			q.blocks = q.blocks[1:]
			q.held -= len(b)
			q.mu.Unlock()
			if n, e := dst.Write(b); e != nil || n != len(b) {
				if e == nil {
					e = io.ErrShortWrite
				}
				q.mu.Lock()
				q.failed, q.blocks = e, nil
				q.mu.Unlock()
				return
			}
		}
	}()
	return q
}

// Write never waits for the encoder.
func (q *pcmQueue) Write(data []byte) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.failed != nil || q.closed {
		return 0, fmt.Errorf("FFmpeg stopped reading sound (%v)", q.failed)
	}
	if q.held >= q.most {
		return 0, errors.New("FFmpeg read no sound for 15 s")
	}
	q.blocks = append(q.blocks, append([]byte(nil), data...))
	q.held += len(data)
	q.more.Signal()
	return len(data), nil
}
func (q *pcmQueue) Close() error {
	q.mu.Lock()
	q.closed = true
	q.more.Signal()
	q.mu.Unlock()
	return nil
}

func captureDelay(attempt int) time.Duration {
	if attempt < 1 { return 2*time.Second }
	if attempt >= 5 { return 20*time.Second }
	return time.Second * (1 << attempt)
}

// Publish once per second. The recorder never sends raw samples to Studio.
type peakMeter struct {
	sync.Mutex
	playback, mic int
	ready bool
}

func peakPCM(p []byte, previous int) int {
	for len(p) >= 2 {
		x := int(int16(binary.LittleEndian.Uint16(p)))
		if x < 0 { x = -x }
		if x > previous { previous = x }
		p = p[2:]
	}
	return previous
}

func peakLabel(x int) string {
	switch {
	case x < 0:
		return "disconnected"
	case x == 0:
		return "silent"
	case x >= 32767:
		return "full scale"
	default:
		return fmt.Sprintf("%.1f dBFS", 20*math.Log10(float64(x)/32768))
	}
}

func (m *peakMeter) label(mic bool) string {
	m.Lock()
	defer m.Unlock()
	if !m.ready { return "Waiting for audio" }
	label := "Playback  " + peakLabel(m.playback)
	if mic { label += "     ·     Mic  " + peakLabel(m.mic) }
	return label
}
