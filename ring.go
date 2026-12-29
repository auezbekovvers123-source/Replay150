package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ring struct {
	rate             adaptiveRate
	allocated, limit int
	sync.Mutex
	chunks              [][]byte
	open                []byte // Whole frames of the second that is still being recorded.
	last                time.Time
	size                int
	readers             int
	reusable            bool
	retired             []byte // One evicted buffer kept until the last snapshot finishes.
	completed           int64
	seconds, chunkBytes int
}

func (r *ring) releaseReader() {
	r.Lock()
	r.readers--
	if r.readers == 0 && r.retired != nil {
		// No future snapshot can reference a chunk already evicted.
		r.reusable = true
	}
	r.Unlock()
}

func (r *ring) read(src io.Reader) error {
	seconds, chunkBytes := r.seconds, r.chunkBytes
	if seconds == 0 {
		seconds = 150
	}
	if chunkBytes == 0 {
		chunkBytes = 580000
	}
	b := bufio.NewReaderSize(src, 188*256)
	var g bytes.Buffer
	r.Lock()
	r.open = nil
	if r.readers == 0 && r.retired != nil {
		g = *bytes.NewBuffer(r.retired[:0])
		r.retired, r.reusable = nil, false
	}
	r.Unlock()
	started, video := false, false
	for {
		p, err := b.Peek(188)
		if err != nil {
			return err
		}
		if p[0] != 71 {
			return errors.New("bad packet")
		}
		// FFmpeg emits a PAT before each forced one-second keyframe.
		// Ignore leading service tables and never publish a header-only chunk.
		pat := p[1] == 0x40 && p[2] == 0
		if !started && !pat {
			b.Discard(188)
			continue
		}
		if pat && video {
			var recycle []byte
			r.Lock()
			r.chunks, r.open = append(r.chunks, g.Bytes()), nil
			r.size += g.Len()
			r.allocated += g.Cap()
			r.last = time.Now()
			r.completed++
			for len(r.chunks) > seconds || r.size > seconds*chunkBytes*5/4 || (r.limit > 0 && r.allocated > r.limit) {
				r.allocated -= cap(r.chunks[0])
				r.size -= len(r.chunks[0])
				if cap(r.chunks[0]) <= chunkBytes*3/2 {
					if r.readers == 0 {
						recycle = r.chunks[0][:0]
					} else if r.reusable && recycle == nil {
						recycle, r.retired, r.reusable = r.retired, r.chunks[0][:0], false
					} else if r.retired == nil {
						r.retired = r.chunks[0][:0]
					}
				}
				r.chunks[0] = nil
				r.chunks = r.chunks[1:]
			}
			if recycle == nil && r.reusable {
				recycle, r.retired, r.reusable = r.retired, nil, false
			}
			r.Unlock()
			g = *bytes.NewBuffer(recycle)
		}
		if pat {
			started = true
			video = false
			g.Reset()
			if g.Cap() < chunkBytes {
				// Avoid bytes.Buffer's geometric growth when the target size changes.
				g = *bytes.NewBuffer(make([]byte, 0, chunkBytes))
			}
		}
		if video && p[1] == 0x41 && p[2] == 0 {
			// A new frame starts, so everything before it is complete. The
			// buffer only grows until this second is done.
			r.Lock()
			r.open = g.Bytes()
			r.Unlock()
		}
		// First mapped stream is video on PID 256. Require a random access
		// indicator and video PES start, not just a repeated program table.
		if p[1] == 0x41 && p[2] == 0 && p[3]&0x30 == 0x30 && p[4] > 0 && p[5]&0x40 != 0 {
			off := 5 + int(p[4])
			if off+4 <= len(p) && p[off] == 0 && p[off+1] == 0 && p[off+2] == 1 && p[off+3]&0xf0 == 0xe0 {
				video = true
			}
		}
		g.Write(p)
		b.Discard(188)
		if g.Len() > 8000000 {
			return errors.New("missing keyframes")
		}
	}
}
// forget drops the newest seconds of a recording that has stopped. A later one
// continues where the rest ends.
func (r *ring) forget(seconds int) {
	r.Lock()
	defer r.Unlock()
	r.open = nil
	for ; seconds > 0 && len(r.chunks) > 0; seconds-- {
		n := len(r.chunks) - 1
		r.size -= len(r.chunks[n])
		r.allocated -= cap(r.chunks[n])
		r.chunks[n] = nil
		r.chunks = r.chunks[:n]
		r.completed--
	}
}

func (r *ring) save(path string, command func(...string) *exec.Cmd) error {
	return r.snapshot(path, command)()
}

// Pin only references at hotkey time. Never copy an entire replay.
func (r *ring) snapshot(path string, command func(...string) *exec.Cmd) func() error {
	return r.snapshotTail(path, command, 0)
}

func (r *ring) snapshotTail(path string, command func(...string) *exec.Cmd, seconds int) func() error {
	r.Lock()
	r.readers++
	chunks := r.chunks
	if seconds > 0 && len(chunks) > seconds {
		chunks = chunks[len(chunks)-seconds:]
	}
	a := append([][]byte(nil), chunks...)
	if seconds == 0 && len(a) > 0 && len(r.open) > 0 {
		a = append(a, r.open) // The moment right before the shortcut.
	}
	r.Unlock()
	return func() error {
		defer r.releaseReader()
		if len(a) == 0 {
			return errors.New("Replay is still starting.")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return fmt.Errorf("cannot open clips folder: %w", err)
		}
		stream := segmentStream{chunks: a}
		err := writeMP4(path, &stream, command)
		if err == nil {
			return nil
		}
		fallback := strings.TrimSuffix(path, ".mp4") + ".ts"
		if e := writeTS(fallback, a); e != nil {
			return fmt.Errorf("MP4 failed (%v). Backup failed (%v)", err, e)
		}
		if e := verifyVideo(fallback, command); e != nil {
			return fmt.Errorf("MP4 failed (%v). Backup could not be verified: %s", err, fallback)
		}
		return fmt.Errorf("MP4 failed (%v). Replay rescued as %s", err, fallback)
	}
}

// Advance a private slice header without altering pinned segments used for TS rescue.
type segmentStream struct {
	chunks [][]byte
	offset int
}

func (s *segmentStream) advance(n int) {
	s.offset += n
	if s.offset == len(s.chunks[0]) {
		s.chunks = s.chunks[1:]
		s.offset = 0
	}
}
func (s *segmentStream) Read(p []byte) (int, error) {
	for len(s.chunks) > 0 {
		n := copy(p, s.chunks[0][s.offset:])
		s.advance(n)
		if n != 0 || len(p) == 0 {
			return n, nil
		}
	}
	return 0, io.EOF
}

func (s *segmentStream) WriteTo(w io.Writer) (int64, error) {
	var total int64
	for len(s.chunks) > 0 {
		b := s.chunks[0][s.offset:]
		n, err := w.Write(b)
		total += int64(n)
		s.advance(n)
		if err != nil {
			return total, err
		}
		if n != len(b) {
			return total, io.ErrShortWrite
		}
	}
	return total, nil
}
func verifyVideo(path string, command func(...string) *exec.Cmd) error {
	// Sample only the opening frame to bound CPU use while gaming.
	cmd := command("-nostdin", "-v", "error", "-threads", "1", "-i", path, "-map", "0:v:0", "-frames:v", "1", "-vf", "scale=16:16", "-pix_fmt", "gray", "-c:v", "rawvideo", "-threads", "1", "-f", "rawvideo", "pipe:1")
	frame, e := cmd.Output()
	if e != nil || len(frame) != 256 {
		return errors.New("no decodable video frame")
	}
	return nil
}

func writeMP4(path string, input io.Reader, command func(...string) *exec.Cmd) error {
	return exportMP4(path, input, command, "-analyzeduration", "500000", "-probesize", "2097152", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0", "-map", "0:a?", "-c", "copy", "-metadata:s:a:0", "title=Playback", "-metadata:s:a:1", "title=Microphone")
}

func trimMP4(path, out string, start, end float64, command func(...string) *exec.Cmd) error {
	return exportMP4(out, nil, command, "-ss", fmt.Sprint(start), "-i", path, "-t", fmt.Sprint(end-start), "-map", "0", "-c", "copy")
}

// Keep incomplete exports out of Studio until a video frame decodes.
func exportMP4(path string, input io.Reader, command func(...string) *exec.Cmd, args ...string) error {
	tmp, e := os.CreateTemp(filepath.Dir(path), ".replay-*.part")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if e = tmp.Close(); e != nil {
		return e
	}
	options := append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)
	c := command(append(options, "-f", "mp4", tmp.Name())...)
	c.Stdin = input
	if _, e = c.Output(); e != nil {
		if ex, ok := e.(*exec.ExitError); ok && len(ex.Stderr) > 0 {
			return fmt.Errorf("%.400s", ex.Stderr)
		}
		return e
	}
	if e = verifyVideo(tmp.Name(), command); e != nil {
		return e
	}
	if _, e = os.Stat(path); !os.IsNotExist(e) {
		return os.ErrExist
	}
	return os.Rename(tmp.Name(), path)
}

func writeTS(path string, a [][]byte) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	for _, b := range a {
		if _, e = f.Write(b); e != nil {
			f.Close()
			return e
		}
	}
	return f.Close()
}

// Decode one downscaled sample for readiness, without continuously decoding.
func (r *ring) sample(command func(...string) *exec.Cmd) error {
	r.Lock()
	if len(r.chunks) == 0 {
		r.Unlock()
		return errors.New("no frames")
	}
	r.readers++
	b := r.chunks[len(r.chunks)-1]
	r.Unlock()
	defer r.releaseReader()
	cmd := command("-nostdin", "-v", "error", "-threads", "1", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0", "-frames:v", "1", "-vf", "scale=16:16", "-pix_fmt", "gray", "-c:v", "rawvideo", "-threads", "1", "-f", "rawvideo", "pipe:1")
	cmd.Stdin = bytes.NewReader(b)
	frame, e := cmd.Output()
	if e != nil || len(frame) != 256 {
		return errors.New("missing frame")
	}
	for _, v := range frame {
		if v > 8 {
			return nil
		}
	}
	return errors.New("sample was black")
}

// Compare decoded frames from the latest complete GOP outside the timed run.
var errUndecodable = errors.New("Video sample could not be decoded")
var errBlack = errors.New("Video sample is black")
var errStill = errors.New("Video sample is still")

func (r *ring) motionCheck(command func(...string) *exec.Cmd) error {
	const pictures = 4
	r.Lock()
	n := len(r.chunks)
	if n == 0 {
		r.Unlock()
		return fmt.Errorf("No complete video segment")
	}
	r.readers++
	recent := append([][]byte(nil), r.chunks[max(n-pictures, 0):]...)
	defer r.releaseReader()
	r.Unlock()
	const size = 64 * 36
	var frames []byte
	var e error
	decode := func(chunks [][]byte, pick, filter string) {
		args := []string{"-nostdin", "-v", "error", "-threads", "1"}
		if pick != "" {
			args = append(args, "-skip_frame", pick)
		}
		c := command(append(args, "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0", "-fps_mode", "passthrough", "-vf", filter, "-frames:v", fmt.Sprint(pictures), "-pix_fmt", "gray", "-c:v", "rawvideo", "-threads", "1", "-f", "rawvideo", "pipe:1")...)
		c.Stdin = &segmentStream{chunks: chunks}
		frames, e = c.Output()
	}
	// Every second starts with a picture that decodes by itself. Reading only
	// those costs a fraction of decoding a whole second beside the game.
	if len(recent) == pictures {
		decode(recent, "nokey", "scale=64:36")
	}
	if e != nil || len(frames) < 3*size {
		decode(recent[len(recent)-1:], "", "fps=4,scale=64:36") // Some encoders mark them in another way.
	}
	if e != nil || len(frames) < 3*size {
		return errUndecodable
	}
	black := true
	for _, pixel := range frames {
		if pixel > 8 {
			black = false
			break
		}
	}
	if black {
		return errBlack
	}
	moving := 0
	for i := size; i+size <= len(frames); i += size {
		changed := 0
		for j, v := range frames[i : i+size] {
			if d := int(v) - int(frames[i-size+j]); d > 8 || d < -8 {
				changed++
			}
		}
		if changed > size/20 {
			moving++
		}
	}
	if moving < 2 {
		return errStill
	}
	return nil
}
