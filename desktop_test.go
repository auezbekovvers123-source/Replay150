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
	for _, burst := range []int{4, 8, 12, 15} {
		var track trackClock
		track.connected(true)
		var sent int64
		var out [blockBytes]byte
		for tick := 1; tick <= 120+int(audioReserve/(10*time.Millisecond)); tick++ {
			if tick <= 120 && tick%burst == 0 {
				for i := tick-burst; i < tick; i++ {
					packet := bytes.Repeat([]byte{byte(i+1), 1, 2, 3}, blockFrames)
					track.put(int64(i*blockFrames), packet, false)
				}
			}
			if dueBlocks(time.Duration(tick)*10*time.Millisecond, sent) == 1 {
				track.take(out[:])
				want := bytes.Repeat([]byte{byte(sent+1), 1, 2, 3}, blockFrames)
				if !bytes.Equal(out[:],want) { t.Fatalf("burst %d, block %d",burst,sent) }
				sent++
			}
		}
		if sent != 120 { t.Fatal(sent) }
	}
}

func TestDeviceRecovery(t *testing.T) {
	var play, mic trackClock
	var a,b [blockBytes]byte
	var both [2*blockBytes]byte
	play.connected(true)
	for i:=0;i<250;i++ {
		connected := i<5 || i>=205
		if i==0 || i==5 || i==205 { mic.connected(connected) }
		at:=int64(i*blockFrames)
		play.put(at,bytes.Repeat([]byte{1,2,3,4},blockFrames),false)
		if connected { mic.put(at,bytes.Repeat([]byte{5,6,7,8},blockFrames),false) }
		if !play.take(a[:]) || mic.take(b[:])!=connected { t.Fatal("device state",i) }
		mixBlock(both[:],a[:],b[:])
		want:=[]byte{1,2,3,4,0,0,0,0}
		if connected { copy(want[4:],[]byte{5,6,7,8}) }
		if !bytes.Equal(both[:],bytes.Repeat(want,blockFrames)){ t.Fatal("track contamination",i) }
	}
}

func TestClockDrift(t *testing.T) {
	for _,direction:=range []int64{-1,1}{
		var tr trackClock
		block:=bytes.Repeat([]byte{1,2,3,4},blockFrames)
		var out [blockBytes]byte
		for i:=int64(0);i<2000;i++{
			tr.put(i*blockFrames+direction*(i/10),block,false)
			if i>=15 { tr.take(out[:]);if !bytes.Equal(out[:],block){t.Fatal("unexpected gap",direction,i)} }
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

func TestMissingPacketClock(t *testing.T) {
	var track trackClock
	var pcm [blockBytes]byte
	track.put(0, pcm[:], false)
	for i := int64(1); i <= 8; i++ {
		at := track.estimate(9*blockFrames, blockFrames, false)
		if at != i*blockFrames {
			t.Fatal("overlap or gap", i, at)
		}
		track.put(at, pcm[:], false)
	}
	if track.estimate(50000, blockFrames, false) != 50000-blockFrames ||
		track.estimate(5000, blockFrames, true) != 5000-blockFrames {
		t.Fatal("failed to resynchronize")
	}
}

func TestPeakLevels(t *testing.T) {
	if peakPCM([]byte{0,128,0,0}, 0) != 32768 || peakPCM([]byte{1,0},20) != 20 ||
		peakLabel(0) != "silent" || peakLabel(-1) != "disconnected" || peakLabel(16384) != "-6.0 dBFS" {
		t.Fatal("incorrect signed PCM level")
	}
}

func TestStudioRecognizesTestClips(t *testing.T) {
	name := "2026-12-28 10-10-10.123 test"
	if !clipName.MatchString(name+".mp4") || !clipName.MatchString(name+"-trim-42.mp4") || clipName.MatchString("../"+name+".mp4") {
		t.Fatal("test clip library validation")
	}
}
