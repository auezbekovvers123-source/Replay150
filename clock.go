package main

import (
	"errors"
	"io"
	"time"
)

// Write audio for elapsed wall time, including time spent blocked by FFmpeg.
// Skipping overdue samples would permanently shift every subsequent packet.
func writePCM(w io.Writer, buf []byte, silence []byte, elapsed time.Duration, sent *int64) ([]byte, error) {
	due := elapsed.Nanoseconds()*48/1000000 - *sent
	if due > 96000 {
		return buf, errors.New("audio stalled for more than two seconds")
	}
	for due > 0 {
		n := due
		if n > 4800 {
			n = 4800
		}
		count := int(n) * 4
		avail := count
		if avail > len(buf) {
			avail = len(buf)
		}
		if avail > 0 {
			if _, e := w.Write(buf[:avail]); e != nil {
				return buf, e
			}
			buf = buf[:copy(buf, buf[avail:])]
		}
		if avail < count {
			if _, e := w.Write(silence[:count-avail]); e != nil {
				return buf, e
			}
		}
		*sent += n
		due -= n
	}
	// Bound accumulated device clock drift without discarding a normal backlog.
	if len(buf) > 19200 {
		copy(buf, buf[len(buf)-3840:])
		buf = buf[:3840]
	}
	return buf, nil
}

// Keep late WASAPI packets in their original order. The common clock delays
// delivery to FFmpeg, not the timestamps of the samples in the output.
const audioReserve = 50 * time.Millisecond

func drainAudio(w io.Writer, buf, silence []byte, elapsed time.Duration, sent *int64) ([]byte, error) {
	if elapsed <= audioReserve {
		return buf, nil
	}
	// Deliver complete 10 ms blocks to keep the two stereo pipes aligned.
	return writePCM(w, buf, silence, (elapsed - audioReserve).Truncate(10*time.Millisecond), sent)
}

// Allow up to half a second of encoder backpressure without blocking WASAPI.
// Sustained stalls must trigger capture recovery instead of dropping samples.
type pcmBlock struct {
	data [1920]byte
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

func interleaveAudio(w io.Writer, a, b io.Reader) {
	var left, right [1920]byte
	var both [3840]byte
	for {
		if _, e := io.ReadFull(a, left[:]); e != nil {
			return
		}
		if _, e := io.ReadFull(b, right[:]); e != nil {
			return
		}
		for i := 0; i < len(left); i += 4 {
			copy(both[2*i:], left[i:i+4])
			copy(both[2*i+4:], right[i:i+4])
		}
		if _, e := w.Write(both[:]); e != nil {
			return
		}
	}
}
