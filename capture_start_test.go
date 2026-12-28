package main

import (
	"bytes"
	"io"
	"testing"
	"time"
)

// slowReader is an encoder that has not started reading yet.
type slowReader struct {
	bytes.Buffer
	start chan bool
}

func (s *slowReader) Write(b []byte) (int, error) { <-s.start; return s.Buffer.Write(b) }
func (s *slowReader) Close() error                { return nil }

// FFmpeg can need seconds to start on a busy PC. That once ended every capture
// after half a second, with nothing in the log.
func TestSlowEncoderStartKeepsSound(t *testing.T) {
	dst := &slowReader{start: make(chan bool)}
	q := newPCMQueue(dst)
	var want bytes.Buffer
	if due := dueBlocks(8*time.Second, 0); due > maxQueued {
		t.Fatal("an 8 s start counts as a failure", due)
	}
	for i := 0; i < 800; i++ {
		b := bytes.Repeat([]byte{byte(i), byte(i >> 8)}, blockBytes/2)
		want.Write(b)
		if _, err := q.Write(b); err != nil {
			t.Fatal(i, err)
		}
	}
	close(dst.start)
	q.Close()
	<-q.done
	if !bytes.Equal(want.Bytes(), dst.Bytes()) {
		t.Fatal("sound was lost or reordered")
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (brokenPipe) Close() error              { return nil }

func TestEncoderFailuresHaveReasons(t *testing.T) {
	stuck := newPCMQueue(&slowReader{start: make(chan bool)})
	var err error
	for i := int64(0); i <= maxQueued+1 && err == nil; i++ {
		_, err = stuck.Write(make([]byte, blockBytes))
	}
	if err == nil || err.Error() == "" {
		t.Fatal("a stuck encoder must end with a reason")
	}
	gone := newPCMQueue(brokenPipe{})
	gone.Write(make([]byte, blockBytes))
	<-gone.done
	if _, err := gone.Write(make([]byte, blockBytes)); err == nil {
		t.Fatal("a closed encoder must be reported")
	}
	if got := statusLine("Capture stopped | FFmpeg ended: exit status 1 | retry 2 in 4 s"); got != "Capture stopped. FFmpeg ended: exit status 1. retry 2 in 4 s" {
		t.Fatal(got)
	}
}
