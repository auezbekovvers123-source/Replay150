package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// sceneHook does inside the test scene what a hook does inside a game: it copies
// the finished picture just before the game shows it. It answers whether that way
// would cost less. It only exists in PlayItBack's own scene and never touches
// another program.
type sceneHook struct {
	name          string
	w, h          int
	every         time.Duration
	next          time.Time
	slots         [3]hookSlot
	work          chan *hookSlot
	ready, closed atomic.Bool
	pipe          uintptr
}
type hookSlot struct {
	texture uintptr
	state   atomic.Int32 // hookFree and so on.
	stamp   int
	data    unsafe.Pointer
	pitch   uint32
}

const (
	hookFree    = iota
	hookCopying // The graphics card is still at it.
	hookWriting // Mapped, and the writer reads it.
	hookDone    // Written, so it can be unmapped.
)

// The order is the pipe's name and the pictures a second.
func (s *sceneView) hookStart(order string) *sceneHook {
	var fps int
	x := &sceneHook{w: s.w, h: s.h, work: make(chan *hookSlot, 3)}
	if n, _ := fmt.Sscan(order, &x.name, &fps); n != 2 || fps <= 0 {
		panic("The hook test got a wrong order.")
	}
	x.every = time.Second / time.Duration(fps)
	about := [11]uint32{uint32(s.w), uint32(s.h), 1, 1, 28, 1, 0, 3, 0, 0x20000, 0} // Only for the processor to read.
	for i := range x.slots {
		checkHR(com(s.dev, 5, uintptr(unsafe.Pointer(&about)), 0, uintptr(unsafe.Pointer(&x.slots[i].texture))))
	}
	size := s.w * s.h * 4
	x.pipe, _, _ = kernel.NewProc("CreateNamedPipeW").Call(uintptr(unsafe.Pointer(wide(x.name))), 2|0x80000, 0, 1, uintptr(size), 0, 0, 0)
	if x.pipe == ^uintptr(0) {
		panic("The hook test could not open its pipe.")
	}
	go x.write()
	return x
}

func (x *sceneHook) write() {
	defer kernel.NewProc("CloseHandle").Call(x.pipe)
	if r, _, e := kernel.NewProc("ConnectNamedPipe").Call(x.pipe, 0); r == 0 && e != syscall.Errno(535) {
		x.closed.Store(true)
		return
	}
	x.ready.Store(true)
	send := func(p unsafe.Pointer, n int) bool {
		var wrote uint32
		r, _, _ := kernel.NewProc("WriteFile").Call(x.pipe, uintptr(p), uintptr(n), uintptr(unsafe.Pointer(&wrote)), 0)
		return r != 0 && int(wrote) == n
	}
	row := x.w * 4
	for slot := range x.work {
		ok := !x.closed.Load()
		if ok && int(slot.pitch) == row {
			ok = send(slot.data, row*x.h)
		} else {
			for y := 0; ok && y < x.h; y++ {
				ok = send(unsafe.Add(slot.data, y*int(slot.pitch)), row)
			}
		}
		if !ok {
			x.closed.Store(true)
		}
		slot.state.Store(hookDone)
	}
}

// step runs right before a picture is shown. It never waits for the card or the writer.
func (x *sceneHook) step(s *sceneView) {
	for i := range x.slots {
		slot := &x.slots[i]
		switch slot.state.Load() {
		case hookCopying:
			var mapped struct {
				Data       unsafe.Pointer
				Row, Depth uint32
			}
			if int32(com(s.ctx, 14, slot.texture, 0, 1, 0x100000, uintptr(unsafe.Pointer(&mapped)))) >= 0 {
				slot.data, slot.pitch = mapped.Data, mapped.Row
				slot.state.Store(hookWriting)
				x.work <- slot
			}
		case hookDone:
			com(s.ctx, 15, slot.texture, 0)
			slot.state.Store(hookFree)
		}
	}
	now := time.Now()
	if !x.ready.Load() || x.closed.Load() || now.Before(x.next) {
		return
	}
	for i := range x.slots {
		if slot := &x.slots[i]; slot.state.Load() == hookFree {
			com(s.ctx, 47, slot.texture, s.buf)
			slot.state.Store(hookCopying)
			if x.next = x.next.Add(x.every); x.next.Before(now) {
				x.next = now.Add(x.every)
			}
			return
		}
	}
}

// stop ends the copies. It is called between tests, so it may wait a moment.
func (x *sceneHook) stop(s *sceneView) {
	x.closed.Store(true)
	for start := time.Now(); time.Since(start) < 2*time.Second; time.Sleep(time.Millisecond) {
		busy := false
		for i := range x.slots {
			slot := &x.slots[i]
			if slot.state.Load() == hookDone {
				com(s.ctx, 15, slot.texture, 0)
				slot.state.Store(hookFree)
			}
			busy = busy || slot.state.Load() == hookWriting
		}
		if !busy {
			for i := range x.slots {
				com(x.slots[i].texture, 2)
			}
			close(x.work)
			return
		}
	}
}

var hookCount int

// orderHook asks the scene for its pictures and waits until the pipe is there.
func orderHook(fps int) (string, error) {
	hookCount++
	name := fmt.Sprintf(`\\.\pipe\PlayItBackScene-%d-%d`, os.Getpid(), hookCount)
	if err := put("hook.txt", fmt.Sprint(name, " ", fps)); err != nil {
		return "", err
	}
	for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(20 * time.Millisecond) {
		if r, _, _ := kernel.NewProc("WaitNamedPipeW").Call(uintptr(unsafe.Pointer(wide(name))), 1); r != 0 {
			return name, nil
		}
		if text, bad := got("scene-failed.txt"); bad {
			return "", errors.New(text)
		}
	}
	return "", errors.New("The scene did not open its pipe")
}

// hookCheck proves on a test machine that the pictures arrive whole, move and keep time.
func hookCheck() error {
	os.MkdirAll(labDir, 0755)
	for _, f := range []string{"stop.txt", "scene.txt", "scene-failed.txt", "hook.txt"} {
		os.Remove(join(labDir, f))
	}
	exe, _ := os.Executable()
	scene := exec.Command(exe, "--benchmark-scene", "self")
	if err := scene.Start(); err != nil {
		return err
	}
	defer func() { scene.Process.Kill(); scene.Wait(); os.Remove(join(labDir, "hook.txt")) }()
	for i := 0; ; i++ {
		if _, ok := got("scene.txt"); ok {
			break
		}
		if text, bad := got("scene-failed.txt"); bad || i > 600 {
			return errors.New("the scene did not start. " + text)
		}
		time.Sleep(100 * time.Millisecond)
	}
	metric := func(i uintptr) int { n, _, _ := user.NewProc("GetSystemMetrics").Call(i); return int(n) }
	size := metric(0) * metric(1) * 4
	var log strings.Builder
	for turn := range 2 { // Twice, because every test starts it anew.
		name, err := orderHook(10)
		if err != nil {
			return err
		}
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		picture, last := make([]byte, size), make([]byte, size)
		moved := 0
		start := time.Now()
		for n := 0; n < 41; n++ {
			for at := 0; at < size; {
				k, err := f.Read(picture[at:])
				if err != nil {
					f.Close()
					return fmt.Errorf("picture %d: %w", n, err)
				}
				at += k
			}
			if n == 0 {
				start = time.Now()
			} else if !bytes.Equal(picture, last) {
				moved++
			}
			picture, last = last, picture
		}
		took := time.Since(start).Seconds()
		f.Close()
		os.Remove(join(labDir, "hook.txt"))
		time.Sleep(500 * time.Millisecond)
		fmt.Fprintf(&log, "turn %d: 40 pictures of %d bytes in %.2f s, %d moved\n", turn+1, size, took, moved)
		if moved < 36 || took < 3.5 || took > 6 {
			return errors.New(log.String())
		}
	}
	if text, bad := got("scene-failed.txt"); bad {
		return errors.New(text)
	}
	put("stop.txt", "stop")
	return os.WriteFile("benchmark-check.hook.txt", []byte(log.String()), 0600)
}
