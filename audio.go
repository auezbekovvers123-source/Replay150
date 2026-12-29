package main

import (
	"fmt"
	"io"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
)

// WASAPI reports QPC positions in 100 ns units. Divide before multiplying
// to avoid integer overflow on machines with long uptimes.
func qpcNow() int64 {
	k := syscall.NewLazyDLL("kernel32.dll")
	var ticks, freq int64
	k.NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&freq)))
	k.NewProc("QueryPerformanceCounter").Call(uintptr(unsafe.Pointer(&ticks)))
	if freq <= 0 {
		return 0
	}
	return ticks/freq*10000000 + ticks%freq*10000000/freq
}

// Avoid dereferencing a null endpoint ID when a device vanishes during GetId.
func endpointID(d *wca.IMMDevice) string {
	if d == nil {
		return ""
	}
	var p *uint16
	hr, _, _ := syscall.SyscallN(d.VTable().GetId, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&p)))
	if p == nil {
		return ""
	}
	defer ole.CoTaskMemFree(uintptr(unsafe.Pointer(p)))
	if int32(hr) < 0 {
		return ""
	}
	return ole.LpOleStrToString(p)
}

func captureDevice(stop <-chan struct{}, track *trackClock, hwnd uintptr, mic bool, start time.Time, origin int64) (changed bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole.CoInitializeEx(0, 0)
	defer ole.CoUninitialize()
	var enumerator *wca.IMMDeviceEnumerator
	var device *wca.IMMDevice
	var client *wca.IAudioClient
	var capture *wca.IAudioCaptureClient
	format := wca.WAVEFORMATEX{WFormatTag: 1, NChannels: 2, NSamplesPerSec: 48000, NAvgBytesPerSec: 192000, NBlockAlign: 4, WBitsPerSample: 16}
	var direction uint32
	flags := uint32(0x80020000)
	if mic {
		direction = 1
		flags = 0x80000000
	}
	if hwnd != 0 {
		client = processClient(hwnd)
		flags = 0x20000
	} else if wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, 1, wca.IID_IMMDeviceEnumerator, &enumerator) == nil {
		defer enumerator.Release()
		if enumerator.GetDefaultAudioEndpoint(direction, 0, &device) == nil {
			defer device.Release()
			if device.Activate(wca.IID_IAudioClient, 23, nil, &client) != nil {
				client = nil
			}
		}
	}
	if client != nil {
		defer client.Release()
		if client.Initialize(0, flags, 2000000, 0, &format, nil) == nil && client.GetService(wca.IID_IAudioCaptureClient, &capture) == nil {
			defer capture.Release()
			if client.Start() != nil {
				capture = nil
			} else {
				defer client.Stop()
			}
		}
	}
	if capture == nil {
		return
	}
	track.connected(true)
	defer track.connected(false)
	currentID := endpointID(device)
	var polls int
	var silence [38400]byte
	tick := time.NewTicker(audioPoll)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		if device != nil && enumerator != nil {
			polls++
			if polls >= int(time.Second/audioPoll) {
				polls = 0
				var next *wca.IMMDevice
				if enumerator.GetDefaultAudioEndpoint(direction, 0, &next) == nil && next != nil {
					id := endpointID(next)
					next.Release()
					if currentID == "" {
						currentID = endpointID(device)
					}
					if id != "" && currentID != "" && id != currentID {
						return true
					}
				}
			}
		}
		for i := 0; i < 32; i++ {
			var data *byte
			var n, flags uint32
			var stamp uint64
			if capture.GetNextPacketSize(&n) != nil {
				return
			}
			if n == 0 {
				break
			}
			if capture.GetBuffer(&data, &n, &flags, nil, &stamp) != nil {
				return
			}
			if n > 9600 {
				capture.ReleaseBuffer(n)
				return
			}
			now := time.Since(start).Microseconds() * 48 / 1000
			at := (int64(stamp) - origin) * 48 / 10000
			if flags&4 != 0 || stamp == 0 || origin == 0 || at > now+480 || at < now-48000 {
				at = track.estimate(now, int64(n), flags&1 != 0)
			}
			pcm := silence[:n*4]
			if flags&2 == 0 && data != nil {
				pcm = unsafe.Slice(data, n*4)
			}
			track.put(at, pcm, flags&1 != 0)
			if capture.ReleaseBuffer(n) != nil {
				return
			}
		}
	}
}

func keepDevice(stop <-chan struct{}, track *trackClock, hwnd uintptr, mic bool, start time.Time, origin int64) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		if captureDevice(stop, track, hwnd, mic, start, origin) {
			continue
		}
		select {
		case <-stop:
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func feedAudio(dst io.WriteCloser, failed chan bool, hwnd uintptr, c settings, meter *peakMeter, start time.Time, origin int64) error {
	var left, right int
	if c.Source == 0 {
		hwnd = 0
	}
	w := newPCMQueue(dst)
	defer w.Close()
	w.most *= 1 + c.Mic
	stop := make(chan struct{})
	defer close(stop)
	var playback, mic trackClock
	go keepDevice(stop, &playback, hwnd, false, start, origin)
	if c.Mic == 1 {
		go keepDevice(stop, &mic, 0, true, start, origin)
	}
	var a, b [blockBytes]byte
	var both [2 * blockBytes]byte
	var batch []byte
	var sent int64
	warned := false
	tick := time.NewTicker(audioFeed)
	defer tick.Stop()
	for range tick.C {
		batch = batch[:0]
		due := dueBlocks(time.Since(start), sent)
		if due > maxQueued { // The PC slept, or this process was frozen.
			return fmt.Errorf("sound fell %d s behind", due/100)
		}
		for ; due > 0; due-- {
			playOK := playback.take(a[:])
			online, micOK := playOK, false
			data := a[:]
			if c.Mic == 1 {
				micOK = mic.take(b[:])
				online = micOK && online
				mixBlock(both[:], a[:], b[:])
				data = both[:]
			}
			if meter != nil {
				left = peakPCM(a[:], left)
				if c.Mic == 1 {
					right = peakPCM(b[:], right)
				}
				if sent%100 == 99 {
					if !playOK {
						left = -1
					}
					if !micOK {
						right = -1
					}
					meter.Lock()
					meter.playback, meter.mic, meter.ready = left, right, true
					meter.Unlock()
					left, right = 0, 0
				}
			}
			if sent >= 100 && warned == online {
				select {
				case failed <- !online:
					warned = !online
				default:
				}
			}
			batch = append(batch, data...)
			sent++
		}
		if len(batch) > 0 {
			if _, err := w.Write(batch); err != nil {
				return err
			}
		}
	}
	return nil
}
