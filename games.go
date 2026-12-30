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

func current() (uintptr, string) {
	h, _, _ := foreground.Call()
	if h == 0 {
		return 0, ""
	}
	path := processPath(h)
	if path == "" {
		return 0, ""
	}
	return h, path
}

// refusal counts failed whole-screen starts for one run of a game.
type refusal struct {
	pid   uint32
	count int
}

func processOf(h uintptr) (pid uint32) {
	getPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// processPath is the normalized executable identity used for games and profiles.
func processPath(h uintptr) string {
	var pid uint32
	getPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	p, e := syscall.OpenProcess(0x1000, false, pid)
	if e != nil {
		return ""
	}
	defer syscall.CloseHandle(p)
	var buf [1024]uint16
	n := uint32(len(buf))
	r, _, _ := query.Call(uintptr(p), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return strings.ToLower(syscall.UTF16ToString(buf[:n]))
}
func loadGames() map[string]bool {
	m := map[string]bool{}
	b, _ := os.ReadFile(gamesFile)
	if json.Unmarshal(b, &m) != nil || m == nil {
		return map[string]bool{}
	}
	return m
}

func saveGames(m map[string]bool) error {
	data, err := json.Marshal(m)
	if err == nil {
		err = os.WriteFile(gamesFile+".tmp", data, 0600)
	}
	if err == nil {
		err = os.Rename(gamesFile+".tmp", gamesFile)
	}
	return err
}
