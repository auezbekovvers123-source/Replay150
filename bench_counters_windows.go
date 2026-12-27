//go:build benchmark

package main

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var pdh = syscall.NewLazyDLL("pdh.dll")
var collect = pdh.NewProc("PdhCollectQueryData")
var values = pdh.NewProc("PdhGetFormattedCounterArrayW")

type counterValue struct {
	name   *uint16
	status uint32
	pad    uint32
	value  float64
}

// Return the busiest physical engine (summed across processes), or
// total dedicated bytes for all adapters. Missing counters stay unknown.
func readCounter(h uintptr, engines bool, prefix string, process *float64) float64 {
	if h == 0 {
		return -1
	}
	var size, n uint32
	read := func(p *byte) uintptr {
		v, _, _ := values.Call(h, 0x8200, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(p)))
		return v
	}
	read(nil)
	if size == 0 || size > 16<<20 {
		return -1
	}
	buf := make([]byte, size)
	if read(&buf[0]) != 0 || n == 0 || int(n)*24 > len(buf) {
		return -1
	}
	sum := map[string]float64{}
	for _, v := range unsafe.Slice((*counterValue)(unsafe.Pointer(&buf[0])), int(n)) {
		if v.status > 1 || math.IsNaN(v.value) || v.name == nil {
			continue
		}
		key := ""
		if engines {
			base := uintptr(unsafe.Pointer(&buf[0]))
			addr := uintptr(unsafe.Pointer(v.name))
			if addr < base || addr >= base+uintptr(len(buf)) {
				continue
			}
			name := syscall.UTF16ToString(unsafe.Slice(v.name, (uintptr(len(buf))-(addr-base))/2))
			i := strings.Index(name, "luid_")
			if i < 0 {
				continue
			}
			key = name[i:]
			if process != nil && strings.HasPrefix(name, prefix) && v.value > *process {
				*process = v.value
			}
		}
		sum[key] += v.value
	}
	high := -1.0
	for _, v := range sum {
		if v > high {
			high = v
		}
	}
	if engines && high > 100 {
		return 100
	}
	return high
}
func sampleLoad(pid int) func() (string, string) {
	var handle syscall.Handle
	if pid > 0 {
		handle, _ = syscall.OpenProcess(0x1000, false, uint32(pid))
	}
	processTime := func() (uint64, bool) {
		if handle == 0 {
			return 0, false
		}
		var start, end, kernel, user uint64
		ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetProcessTimes").Call(
			uintptr(handle), uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end)),
			uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user)))
		return kernel + user, ok != 0
	}
	prefix := fmt.Sprintf("pid_%d_", pid)
	var q, gpu, mem uintptr
	pdh.NewProc("PdhOpenQueryW").Call(0, 0, uintptr(unsafe.Pointer(&q)))
	if q != 0 {
		add := pdh.NewProc("PdhAddEnglishCounterW")
		add.Call(q, uintptr(unsafe.Pointer(wide("\\GPU Engine(*)\\Utilization Percentage"))), 0, uintptr(unsafe.Pointer(&gpu)))
		add.Call(q, uintptr(unsafe.Pointer(wide("\\GPU Adapter Memory(*)\\Dedicated Usage"))), 0, uintptr(unsafe.Pointer(&mem)))
		collect.Call(q)
	}
	times := func() (uint64, uint64) {
		var i, k, u uint64
		syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemTimes").Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
		return i, k + u
	}
	idle, total := times()
	initial, available := processTime()
	stop := make(chan bool)
	out := make(chan [2]string, 1)
	go func() {
		if handle != 0 {
			defer syscall.CloseHandle(handle)
		}
		timer := time.NewTicker(2 * time.Second)
		defer timer.Stop()
		if q != 0 {
			defer pdh.NewProc("PdhCloseQuery").Call(q)
		}
		var sums [4]float64
		var counts [4]int
		for {
			select {
			case <-stop:
				i, t := times()
				cpu := "–"
				if t > total {
					cpu = fmt.Sprintf("%.1f%%", 100*(1-float64(i-idle)/float64(t-total)))
				}
				show := func(id int, unit string) string {
					if counts[id] == 0 {
						return "–"
					}
					return fmt.Sprintf("%.1f%s", sums[id]/float64(counts[id]), unit)
				}
				encoder := ""
				if pid > 0 {
					share := "–"
					if end, ok := processTime(); available && ok && end >= initial && t > total {
						share = fmt.Sprintf("%.2f%%", 100*float64(end-initial)/float64(t-total))
					}
					encoder = "CPU " + share + " · GPU " + show(3, "%")
				}
				out <- [2]string{cpu + " / " + show(0, "%") + " / " + show(1, " GiB") + " / " + show(2, " GiB"), encoder}
				return
			case <-timer.C:
				var m [8]uint64
				m[0] = 64
				syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m[0])))
				if q != 0 {
					collect.Call(q)
				}
				engine := -1.0
				busy := readCounter(gpu, true, prefix, &engine)
				for j, v := range []float64{busy, float64(m[1]-m[2]) / (1 << 30), readCounter(mem, false, "", nil) / (1 << 30), engine} {
					if v >= 0 {
						sums[j] += v
						counts[j]++
					}
				}
			}
		}
	}()
	return func() (string, string) {
		close(stop)
		v := <-out
		return v[0], v[1]
	}
}
