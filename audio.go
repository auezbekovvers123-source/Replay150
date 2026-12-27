package main

import (
	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"io"
	"runtime"
	"time"
	"unsafe"
)

func audio(dst io.WriteCloser, failed chan bool, hwnd uintptr, mic bool, start time.Time) {
	w := newPCMQueue(dst)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer w.Close()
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
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	buf := make([]byte, 0, 57600)

	sent := int64(0)
	var silent [38400]byte
	warned := false
	for range tick.C {
		if capture != nil {
			for i := 0; i < 16; i++ {
				var data *byte
				var n, flags uint32
				if capture.GetNextPacketSize(&n) != nil {
					return
				}
				if n == 0 {
					break
				}
				if capture.GetBuffer(&data, &n, &flags, nil, nil) != nil {
					return
				}
				if n > 9600 {
					capture.ReleaseBuffer(n)
					return
				}
				if flags&2 != 0 || data == nil {
					buf = append(buf, silent[:n*4]...)
				} else {
					buf = append(buf, unsafe.Slice(data, n*4)...)
				}
				if capture.ReleaseBuffer(n) != nil {
					return
				}
			}
		}
		if capture == nil && !warned {
			failed <- true
			warned = true
		}
		var err error
		buf, err = drainAudio(w, buf, silent[:], time.Since(start), &sent)
		if err != nil {
			return
		}
	}
}

// Feed two stereo sources to one raw PCM pipe without dropping either track.
func feedAudio(w io.WriteCloser, failed chan bool, hwnd uintptr, c settings) {
	start := time.Now()
	if c.Source == 0 {
		hwnd = 0
	}
	if c.Mic == 0 {
		audio(w, failed, hwnd, false, start)
		return
	}
	defer w.Close()
	a, x := io.Pipe()
	b, y := io.Pipe()
	defer a.Close()
	defer b.Close()
	go audio(x, failed, hwnd, false, start)
	go audio(y, failed, 0, true, start)
	interleaveAudio(w, a, b)
}
