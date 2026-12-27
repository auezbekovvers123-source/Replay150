package main

import (
	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"io"
	"runtime"
	"time"
	"unsafe"
)

func audio(w io.WriteCloser, failed chan bool) {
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
	if wca.CoCreateInstance(wca.CLSID_MMDeviceEnumerator, 0, 1, wca.IID_IMMDeviceEnumerator, &enumerator) == nil {
		defer enumerator.Release()
		if enumerator.GetDefaultAudioEndpoint(0, 0, &device) == nil {
			defer device.Release()
			if device.Activate(wca.IID_IAudioClient, 23, nil, &client) == nil {
				defer client.Release()
				if client.Initialize(0, 0x80020000, 1000000, 0, &format, nil) == nil && client.GetService(wca.IID_IAudioCaptureClient, &capture) == nil {
					defer capture.Release()
					if client.Start() != nil {
						capture = nil
					} else {
						defer client.Stop()
					}
				}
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
		if len(buf) > 19200 {
			copy(buf, buf[len(buf)-3840:])
			buf = buf[:3840]
		}
		// Account for Windows timer jitter. Keep the PCM clock aligned to elapsed time.
		due := time.Since(start).Nanoseconds()*48/1000000 - sent
		if due <= 0 {
			continue
		}
		if due > 4800 {
			sent += due - 4800
			due = 4800
		}
		count := int(due) * 4
		n := count
		if len(buf) < n {
			n = len(buf)
		}
		if n > 0 {
			if _, e := w.Write(buf[:n]); e != nil {
				return
			}
			buf = buf[:copy(buf, buf[n:])]
		}
		if n < count {
			if _, e := w.Write(silent[:count-n]); e != nil {
				return
			}
		}
		sent += due
	}
}
