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
