package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPanelFields(t *testing.T) {
	c := defaults
	fields := nativeFields(&c)
	if len(fields) != 14 {
		t.Fatal(len(fields))
	}
	for i, p := range fields {
		found := false
		for _, v := range nativeChoices(i) {
			if nativeOption(i, v) == "" {
				t.Fatal(i, v)
			}
			if v == *p {
				found = true
			}
		}
		if !found {
			t.Fatal("default missing", i)
		}
	}
	q := panelRequest{Base: defaults, Next: defaults}
	q.Next.Height = 0
	calls := 0
	save := func(c settings) error { calls++; return nil }
	if q.apply(defaults, save) != nil {
		t.Fatal("source rejected")
	}
	if q.apply(q.Next, save) == nil {
		t.Fatal("stale write")
	}
	q.Next.AudioKbps = 0
	q.Next.Mic = 1
	if q.apply(defaults, save) == nil || calls != 1 {
		t.Fatal("invalid mic accepted")
	}
}
func TestPanelPipe(t *testing.T) {
	in, w := io.Pipe()
	r, out := io.Pipe()
	requests := make(chan panelRequest)
	done := make(chan struct{})
	exited := make(chan bool)
	go func() { servePanel(in, out, requests, done); close(exited) }()
	go func() { q := <-requests; q.reply <- panelState{Status: q.Action, Config: defaults} }()
	if e := json.NewEncoder(w).Encode(panelRequest{Action: "status"}); e != nil {
		t.Fatal(e)
	}
	var s panelState
	if json.NewDecoder(r).Decode(&s) != nil || s.Status != "status" || s.Config != defaults {
		t.Fatal(s)
	}
	w.Close()
	close(done)
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("orphan panel")
	}
}
func TestPanelPaths(t *testing.T) {
	dir := t.TempDir()
	name := "2026-12-27 16-00-00.001.mp4"
	if e := os.WriteFile(filepath.Join(dir, name), nil, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := panelClip(dir, name); e != nil {
		t.Fatal(e)
	}
	if _, e := panelClip(dir, "../"+name); e == nil {
		t.Fatal("escaped gallery")
	}
	if (panelRequest{Name: name, Start: 5, End: 3}).trim(dir) == nil {
		t.Fatal("invalid trim")
	}
}

type captureOutput struct{ bytes.Buffer }

func (c *captureOutput) Close() error { return nil }
func TestLateStereoPackets(t *testing.T) {
	var raw, expected bytes.Buffer
	var sent int64
	var buf []byte
	silence := make([]byte, 38400)
	for tick := 1; tick <= 105; tick++ {
		if tick%4 == 0 && tick <= 100 {
			for j := 0; j < 4; j++ {
				packet := bytes.Repeat([]byte{byte(tick + j), 1, 2, 3}, 480)
				expected.Write(packet)
				buf = append(buf, packet...)
			}
		}
		var err error
		buf, err = drainAudio(&raw, buf, silence, time.Duration(tick)*10*time.Millisecond, &sent)
		if err != nil {
			t.Fatal(err)
		}
	}
	if sent != 48000 || !bytes.Equal(raw.Bytes(), expected.Bytes()) {
		t.Fatal("inserted silence or lost samples", sent)
	}
	mic := bytes.Repeat([]byte{10, 20, 30, 40}, 48000)
	var joined bytes.Buffer
	interleaveAudio(&joined, &raw, bytes.NewReader(mic))
	if joined.Len() != 384000 {
		t.Fatal(joined.Len())
	}
	for i := 0; i < 48000; i++ {
		if !bytes.Equal(joined.Bytes()[8*i:8*i+4], expected.Bytes()[4*i:4*i+4]) || !bytes.Equal(joined.Bytes()[8*i+4:8*i+8], mic[:4]) {
			t.Fatal(i)
		}
	}
}
func TestBufferedWriter(t *testing.T) {
	dst := new(captureOutput)
	q := newPCMQueue(dst)
	data := bytes.Repeat([]byte{1, 2, 3, 4}, 480*30)
	if n, e := q.Write(data); n != len(data) || e != nil {
		t.Fatal(n, e)
	}
	q.Close()
	<-q.done
	if !bytes.Equal(dst.Bytes(), data) {
		t.Fatal("incorrect queue output")
	}
}
