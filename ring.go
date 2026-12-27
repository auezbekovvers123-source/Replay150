package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

type ring struct {
	sync.Mutex
	chunks  [][]byte
	last    time.Time
	size    int
	readers int
}

func (r *ring) read(src io.Reader) error {
	b := bufio.NewReaderSize(src, 188*256)
	var p [188]byte
	var g bytes.Buffer
	for {
		if _, err := io.ReadFull(b, p[:]); err != nil {
			return err
		}
		if p[0] != 71 {
			return errors.New("bad packet")
		}
		if p[1] == 64 && p[2] == 0 && g.Len() > 0 {
			var recycle []byte
			r.Lock()
			r.chunks = append(r.chunks, g.Bytes())
			r.size += g.Len()
			r.last = time.Now()
			for len(r.chunks) > 150 || r.size > 110000000 {
				r.size -= len(r.chunks[0])
				if r.readers == 0 && cap(r.chunks[0]) <= 700000 {
					recycle = r.chunks[0][:0]
				}
				r.chunks[0] = nil
				r.chunks = r.chunks[1:]
			}
			r.Unlock()
			g = *bytes.NewBuffer(recycle)
			g.Grow(580000)
		}
		g.Write(p[:])
		if g.Len() > 8000000 {
			return errors.New("missing keyframes")
		}
	}
}
func (r *ring) save(path string) error {
	r.Lock()
	r.readers++
	defer func() { r.Lock(); r.readers--; r.Unlock() }()
	a := append([][]byte(nil), r.chunks...)
	r.Unlock()
	if len(a) == 0 {
		return errors.New("Replay is still starting.")
	}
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
