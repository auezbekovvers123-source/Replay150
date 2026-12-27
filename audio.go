package main

import (
	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"io"
	"runtime"
	"time"
	"unsafe"
)

func audio(w io.WriteCloser, failed chan bool, hwnd uintptr, mic bool) {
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
		if client.Initialize(0, flags, 1000000, 0, &format, nil) == nil && client.GetService(wca.IID_IAudioCaptureClient, &capture) == nil {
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
	buf := make([]byte, 0, 24000)
	start := time.Now()
	sent := int64(0)
	var silent [19200]byte
	warned := false
	for range tick.C {
		if capture != nil {
			for i := 0; i < 16; i++ {
				var data *byte
				var n, flags uint32
				if capture.GetNextPacketSize(&n) != nil {
					capture = nil
					break
				}
				if n == 0 {
					break
				}
				if capture.GetBuffer(&data, &n, &flags, nil, nil) != nil {
					capture = nil
					break
				}
				if n > 4800 {
					capture.ReleaseBuffer(n)
					continue
				}
				if flags&2 != 0 || data == nil {
					buf = append(buf, silent[:n*4]...)
				} else {
					buf = append(buf, unsafe.Slice(data, n*4)...)
				}
				capture.ReleaseBuffer(n)
			}
		}
		if capture == nil && !warned {
			failed <- true
			warned = true
		}
		var err error
		buf, err = writePCM(w, buf, silent[:], time.Since(start), &sent)
		if err != nil {
			return
		}
	}
}

// Feed two stereo sources to one raw PCM pipe without dropping either track.
func feedAudio(w io.WriteCloser, failed chan bool, hwnd uintptr, c settings) {
	if c.Source == 0 {
		hwnd = 0
	}
	if c.Mic == 0 {
		audio(w, failed, hwnd, false)
		return
	}
	defer w.Close()
	a, x := io.Pipe()
	b, y := io.Pipe()
	defer a.Close()
	defer b.Close()
	go audio(x, failed, hwnd, false)
	go audio(y, failed, 0, true)
	var left, right [1920]byte
	var both [3840]byte
	for {
		if _, e := io.ReadFull(a, left[:]); e != nil {
			return
		}
		if _, e := io.ReadFull(b, right[:]); e != nil {
			return
		}
		for i := 0; i < len(left); i += 4 {
			copy(both[2*i:], left[i:i+4])
			copy(both[2*i+4:], right[i:i+4])
		}
		if _, e := w.Write(both[:]); e != nil {
			return
		}
	}
}
