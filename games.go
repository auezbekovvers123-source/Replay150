package main

import (
	"encoding/json"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

var gamesFile = join(home, "games.json")
var selectGame = make(chan string, 1)
var foreground = user.NewProc("GetForegroundWindow")
var getPID = user.NewProc("GetWindowThreadProcessId")
var query = kernel.NewProc("QueryFullProcessImageNameW")
var power = kernel.NewProc("GetSystemPowerStatus")

func plugged() bool {
	var status [12]byte
	r, _, _ := power.Call(uintptr(unsafe.Pointer(&status)))
	return r != 0 && status[0] == 1
}
func current() (uintptr, string) {
	h, _, _ := foreground.Call()
	if h == 0 {
		return 0, ""
	}
	var pid uint32
	getPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	p, e := syscall.OpenProcess(0x1000, false, pid)
	if e != nil {
		return 0, ""
	}
	defer syscall.CloseHandle(p)
	var buf [1024]uint16
	n := uint32(len(buf))
	r, _, _ := query.Call(uintptr(p), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return 0, ""
	}
	return h, strings.ToLower(syscall.UTF16ToString(buf[:n]))
}
func loadGames() map[string]bool {
	m := map[string]bool{}
	b, _ := os.ReadFile(gamesFile)
	if json.Unmarshal(b, &m) != nil || m == nil {
		return map[string]bool{}
	}
	return m
}
