package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// The Windows sound device behind the clip player.

type waveFormat struct {
	tag, channels      uint16
	rate, bytesPerSec  uint32
	align, bits, extra uint16
}
type waveHeader struct {
	data           uintptr
	length, played uint32
	user           uintptr
	flags, loops   uint32
	next, reserved uintptr
}
type waveSpeaker struct {
	mu     sync.Mutex
	handle uintptr
	head   [6]waveHeader
	data   [6][soundChunk]byte
	next   int
	last   uint32
}

var waveCalls = syscall.NewLazyDLL("winmm.dll")

// Windows holds pointers into an open device, so keep it reachable.
var openSpeakers sync.Map

//go:uintptrescapes
func wave(name string, args ...uintptr) uintptr {
	v, _, _ := proc(waveCalls, name).Call(args...)
	return v
}

func openSpeaker() (speaker, error) {
	s := &waveSpeaker{}
	openSpeakers.Store(s, true)
	format := waveFormat{1, 2, soundRate, soundRate * 4, 4, 16, 0}
	if v := wave("waveOutOpen", uintptr(unsafe.Pointer(&s.handle)), 0xffffffff, uintptr(unsafe.Pointer(&format)), 0, 0, 0); v != 0 {
		openSpeakers.Delete(s)
		return nil, fmt.Errorf("no sound device (%d)", v)
	}
	for i := range s.head {
		s.head[i] = waveHeader{data: uintptr(unsafe.Pointer(&s.data[i][0])), length: soundChunk}
		if wave("waveOutPrepareHeader", s.handle, uintptr(unsafe.Pointer(&s.head[i])), 48) != 0 {
			s.close()
			return nil, fmt.Errorf("the sound device refused a buffer")
		}
		s.head[i].flags |= 1 // Done, so free to use.
	}
	return s, nil
}
func (s *waveSpeaker) write(b []byte) bool {
	for {
		s.mu.Lock()
		if s.handle == 0 {
			s.mu.Unlock()
			return false
		}
		h := &s.head[s.next]
		if atomic.LoadUint32(&h.flags)&1 != 0 {
			copy(s.data[s.next][:], b)
			s.next = (s.next + 1) % len(s.head)
			ok := wave("waveOutWrite", s.handle, uintptr(unsafe.Pointer(h)), 48) == 0
			s.mu.Unlock()
			return ok
		}
		s.mu.Unlock()
		time.Sleep(4 * time.Millisecond)
	}
}
func (s *waveSpeaker) played() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := [3]uint32{4} // Bytes. A device may answer in samples instead.
	if s.handle != 0 && wave("waveOutGetPosition", s.handle, uintptr(unsafe.Pointer(&at)), 12) == 0 {
		n := at[1]
		if at[0] == 2 {
			n *= 4
		} else if at[0] != 4 {
			n = s.last
		}
		s.last = n
	}
	return float64(s.last) / 4 / soundRate
}
func (s *waveSpeaker) pause(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle == 0 {
		return
	}
	if on {
		wave("waveOutPause", s.handle)
	} else {
		wave("waveOutRestart", s.handle)
	}
}
func (s *waveSpeaker) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handle == 0 {
		return
	}
	wave("waveOutReset", s.handle)
	for i := range s.head {
		wave("waveOutUnprepareHeader", s.handle, uintptr(unsafe.Pointer(&s.head[i])), 48)
	}
	if wave("waveOutClose", s.handle) == 0 {
		openSpeakers.Delete(s) // Otherwise keep the memory: the device may still read it.
	}
	s.handle = 0
}
