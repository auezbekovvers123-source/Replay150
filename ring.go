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
	allocated, limit int
	sync.Mutex
	chunks              [][]byte
	last                time.Time
	size                int
	readers             int
	completed           int64
	seconds, chunkBytes int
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
	var p [188]byte
	var g bytes.Buffer
	started, video := false, false
	for {
		if _, err := io.ReadFull(b, p[:]); err != nil {
			return err
		}
		if p[0] != 71 {
			return errors.New("bad packet")
		}
		// FFmpeg emits a PAT before each forced one-second keyframe.
		// Ignore leading service tables and never publish a header-only chunk.
		pat := p[1] == 0x40 && p[2] == 0
		if !started && !pat {
			continue
		}
		if pat && video {
			var recycle []byte
			r.Lock()
			r.chunks = append(r.chunks, g.Bytes())
			r.size += g.Len()
			r.allocated += g.Cap()
			r.last = time.Now()
			r.completed++
			for len(r.chunks) > seconds || r.size > seconds*chunkBytes*5/4 || (r.limit > 0 && r.allocated > r.limit) {
				r.allocated -= cap(r.chunks[0])
				r.size -= len(r.chunks[0])
				if r.readers == 0 && cap(r.chunks[0]) <= chunkBytes*3/2 {
					recycle = r.chunks[0][:0]
				}
				r.chunks[0] = nil
				r.chunks = r.chunks[1:]
			}
			r.Unlock()
			g = *bytes.NewBuffer(recycle)
		}
		if pat {
			started = true
			video = false
			g.Reset()
			g.Grow(chunkBytes)
		}
		// First mapped stream is video on PID 256. Require a random access
		// indicator and video PES start, not just a repeated program table.
		if p[1] == 0x41 && p[2] == 0 && p[3]&0x30 == 0x30 && p[4] > 0 && p[5]&0x40 != 0 {
			off := 5 + int(p[4])
			if off+4 <= len(p) && p[off] == 0 && p[off+1] == 0 && p[off+2] == 1 && p[off+3]&0xf0 == 0xe0 {
				video = true
			}
		}
		g.Write(p[:])
		if g.Len() > 8000000 {
			return errors.New("missing keyframes")
		}
	}
}
func (r *ring) save(path string, command func(...string) *exec.Cmd) error {
	return r.snapshot(path, command)()
}

// Pin only references at hotkey time. Never copy an entire replay.
func (r *ring) snapshot(path string, command func(...string) *exec.Cmd) func() error {
	r.Lock()
	r.readers++

	a := append([][]byte(nil), r.chunks...)
	r.Unlock()
	return func() error {
		defer func() { r.Lock(); r.readers--; r.Unlock() }()
		if len(a) == 0 {
			return errors.New("Replay is still starting.")
		}
		parts := make([]io.Reader, len(a))
		for i, b := range a {
			parts[i] = bytes.NewReader(b)
		}
		err := writeMP4(path, io.MultiReader(parts...), command)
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
	tmp, e := os.CreateTemp(filepath.Dir(path), ".replay-*.part")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if e = tmp.Close(); e != nil {
		return e
	}
	c := command("-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-f", "mpegts", "-i", "pipe:0", "-map", "0:v:0", "-map", "0:a?", "-c", "copy", "-metadata:s:a:0", "title=Playback", "-metadata:s:a:1", "title=Microphone", "-f", "mp4", tmp.Name())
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
	defer func() { r.Lock(); r.readers--; r.Unlock() }()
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
