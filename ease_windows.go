package main

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// ease asks Windows to let other programs' graphics work, such as the game's, go
// before this program's. Windows can refuse until the program has started to use
// the graphics card, so this keeps asking for a few seconds.
func ease(pid int) error {
	const belowNormal = 1
	handle, err := syscall.OpenProcess(0x600, false, uint32(pid)) // Query and set information.
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)
	gdi := syscall.NewLazyDLL("gdi32.dll")
	set, get := gdi.NewProc("D3DKMTSetProcessSchedulingPriorityClass"), gdi.NewProc("D3DKMTGetProcessSchedulingPriorityClass")
	if set.Find() != nil || get.Find() != nil {
		return fmt.Errorf("this Windows cannot change graphics priority")
	}
	var code, now uintptr
	for start := time.Now(); time.Since(start) < 4*time.Second; time.Sleep(50 * time.Millisecond) {
		code, _, _ = set.Call(uintptr(handle), belowNormal)
		var level uint32 = 99
		get.Call(uintptr(handle), uintptr(unsafe.Pointer(&level)))
		if now = uintptr(level); uint32(code) == 0 && now == belowNormal {
			return nil
		}
	}
	return fmt.Errorf("Windows kept the graphics priority at %d, code 0x%08x", now, uint32(code))
}

func easeCheck(pid string) {
	n, _ := strconv.Atoi(pid)
	if err := ease(n); err != nil {
		os.WriteFile("benchmark-check.ease.txt", []byte("FAILED: "+err.Error()), 0600)
		os.Exit(1)
	}
	os.WriteFile("benchmark-check.ease.txt", []byte("Graphics priority lowered"), 0600)
}
