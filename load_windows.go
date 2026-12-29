package main

import (
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// recorderLoad measures what the recorder and its FFmpeg use until the returned
// function is called. It reads Windows' own counters and never touches the game.
func recorderLoad(ffmpeg int) func() checkLoad {
	pids := []int{ffmpeg, syscall.Getpid()}
	used := func() (sum uint64) {
		for _, pid := range pids {
			h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // Limited query.
			if err != nil {
				continue
			}
			var t [4]syscall.Filetime
			if syscall.GetProcessTimes(h, &t[0], &t[1], &t[2], &t[3]) == nil {
				for _, v := range t[2:] {
					sum += uint64(v.HighDateTime)<<32 | uint64(v.LowDateTime)
				}
			}
			syscall.CloseHandle(h)
		}
		return
	}
	start, before := time.Now(), used()
	stop, out := make(chan bool), make(chan float64, 1)
	go func() { out <- graphicsShare(pids, stop) }()
	return func() checkLoad {
		cpu, after := -1.0, used()
		if after > before {
			cpu = 100 * float64(after-before) / 1e7 / time.Since(start).Seconds() / float64(runtime.NumCPU())
		}
		close(stop)
		return checkLoad{CPU: cpu, GPU: <-out}
	}
}

// graphicsShare is the average use of the busiest graphics engine that a game
// also needs. Video encoding has its own engine and is left out.
func graphicsShare(pids []int, stop chan bool) float64 {
	pdh := syscall.NewLazyDLL("pdh.dll")
	open := pdh.NewProc("PdhOpenQueryW")
	if open.Find() != nil {
		<-stop
		return -1
	}
	var query, counter uintptr
	open.Call(0, 0, uintptr(unsafe.Pointer(&query)))
	if query == 0 {
		<-stop
		return -1
	}
	defer func() { pdh.NewProc("PdhCloseQuery").Call(query) }()
	pdh.NewProc("PdhAddEnglishCounterW").Call(query, uintptr(unsafe.Pointer(wide(`\GPU Engine(*)\Utilization Percentage`))), 0, uintptr(unsafe.Pointer(&counter)))
	collect := pdh.NewProc("PdhCollectQueryData")
	collect.Call(query)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	sum, n := 0.0, 0
	for {
		select {
		case <-stop:
			if n == 0 {
				return -1
			}
			return sum / float64(n)
		case <-tick.C:
			collect.Call(query)
			if v, ok := busiestEngine(pdh, counter, pids); ok {
				sum += v
				n++
			}
		}
	}
}
func busiestEngine(pdh *syscall.LazyDLL, counter uintptr, pids []int) (float64, bool) {
	if counter == 0 {
		return 0, false
	}
	var size, n uint32
	read := func(p unsafe.Pointer) uintptr {
		v, _, _ := pdh.NewProc("PdhGetFormattedCounterArrayW").Call(counter, 0x8200, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&n)), uintptr(p))
		return v
	}
	read(nil)
	if size == 0 || size > 16<<20 {
		return 0, false
	}
	type value struct {
		name        *uint16
		status, pad uint32
		value       float64
	}
	buf := make([]uint64, size/8+1)
	if read(unsafe.Pointer(&buf[0])) != 0 || n == 0 || int(n)*24 > len(buf)*8 {
		return 0, false
	}
	base, end := uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&buf[0]))+uintptr(len(buf)*8)
	engines := map[string]float64{}
	for _, v := range unsafe.Slice((*value)(unsafe.Pointer(&buf[0])), int(n)) {
		at := uintptr(unsafe.Pointer(v.name))
		if v.status > 1 || v.value != v.value || at < base || at >= end {
			continue
		}
		name := syscall.UTF16ToString(unsafe.Slice(v.name, (end-at)/2))
		if strings.Contains(name, "VideoEncode") || strings.Contains(name, "VideoDecode") {
			continue
		}
		for _, pid := range pids {
			if prefix := fmt.Sprintf("pid_%d_", pid); strings.HasPrefix(name, prefix) {
				engines[name[len(prefix):]] += v.value
			}
		}
	}
	high := 0.0 // No engine of ours means no use at all.
	for _, v := range engines {
		high = max(high, v)
	}
	return min(high, 100), true
}
