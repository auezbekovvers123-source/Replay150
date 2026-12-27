package main

import (
	"fmt"
	"runtime"
	"unsafe"
)

type keyRequest struct {
	cfg   settings
	reply chan error
}

var keyThread = make(chan uint32, 1)
var keyUpdates = make(chan keyRequest, 1)

func updateKeys(c settings) error {
	id := <-keyThread
	keyThread <- id
	r := keyRequest{c, make(chan error, 1)}
	keyUpdates <- r
	ok, _, err := user.NewProc("PostThreadMessageW").Call(uintptr(id), 0x8001, 0, 0)
	if ok == 0 {
		<-keyUpdates
		return err
	}
	return <-r.reply
}
func keys(c settings) {
	runtime.LockOSThread()
	var msg [6]uintptr
	user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	id, _, _ := kernel.NewProc("GetCurrentThreadId").Call()
	keyThread <- uint32(id)
	var bound [2]int
	unregister := func(id int) {
		if id != 0 {
			user.NewProc("UnregisterHotKey").Call(0, uintptr(id))
		}
	}
	// Acquire replacements before releasing existing registrations.
	bind := func(next settings, initial bool) error {
		desired := [2]int{next.SaveKey, 100 + next.GameKey}
		var added []int
		for i, k := range desired {
			if k == bound[i] {
				continue
			}
			ok, _, _ := user.NewProc("RegisterHotKey").Call(0, uintptr(k), uintptr(0x4001+i*2), uintptr(0x6f+k%100))
			if ok == 0 {
				err := fmt.Errorf("%sF%d is busy. Pick another key in Controls.", []string{"Alt+", "Ctrl+Alt+"}[i], k%100)
				if initial {
					go ask(err.Error(), 48)
					desired[i] = 0
					continue
				}
				for _, n := range added {
					unregister(n)
				}
				return err
			}
			added = append(added, k)
		}
		for i, k := range desired {
			if bound[i] != k {
				unregister(bound[i])
				bound[i] = k
			}
		}
		return nil
	}
	bind(c, true)
	for {
		r, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		switch uint32(msg[1]) {
		case 0x8001:
			q := <-keyUpdates
			q.reply <- bind(q.cfg, false)
		case 0x312:
			if int(msg[2]) == bound[1] {
				_, name := current()
				select {
				case selectGame <- name:
				default:
				}
			} else if int(msg[2]) == bound[0] {
				requestSave()
			}
		}
	}
}
