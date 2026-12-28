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

// A slow encoder may queue up to 500 ms. It cannot block either device.
type pcmBlock struct {
	data [2*blockBytes]byte
	n    int
}
type pcmQueue struct {
	blocks chan pcmBlock
	done   chan struct{}
}

func newPCMQueue(dst io.WriteCloser) *pcmQueue {
	q := &pcmQueue{make(chan pcmBlock, 50), make(chan struct{})}
	go func() {
		defer close(q.done)
		defer dst.Close()
		for b := range q.blocks {
			n, e := dst.Write(b.data[:b.n])
			if e != nil || n != b.n {
				return
			}
		}
	}()
	return q
}
func (q *pcmQueue) Write(data []byte) (int, error) {
	written := 0
	for len(data) > 0 {
		var b pcmBlock
		b.n = copy(b.data[:], data)
		select {
		case <-q.done:
			return written, io.ErrClosedPipe
		case q.blocks <- b:
			written += b.n
			data = data[b.n:]
		default:
			return written, errors.New("encoder audio queue stalled")
		}
	}
	return written, nil
}
func (q *pcmQueue) Close() error { close(q.blocks); return nil }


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
