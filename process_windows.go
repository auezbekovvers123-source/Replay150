package main

import (
	"github.com/go-ole/go-ole"
	"github.com/moutend/go-wca/pkg/wca"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Windows 11 process loopback. A new handler belongs to each activation.
type completion struct {
	table *[4]uintptr
	refs  int32
	ready chan struct{}
}

var handlers sync.Map
var completionTable = [4]uintptr{syscall.NewCallback(queryHandler), syscall.NewCallback(retainHandler), syscall.NewCallback(releaseHandler), syscall.NewCallback(completeHandler)}
var handlerIID = ole.NewGUID("{41D949AB-9862-444A-80F6-C261334DA5EB}")
var agileIID = ole.NewGUID("{94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90}")

func queryHandler(h *completion, iid *ole.GUID, out **completion) uintptr {
	*out = nil
	if *iid != *ole.IID_IUnknown && *iid != *agileIID && *iid != *handlerIID {
		return 0x80004002
	}
	*out = h
	retainHandler(h)
	return 0
}
func retainHandler(h *completion) uintptr { return uintptr(atomic.AddInt32(&h.refs, 1)) }
func releaseHandler(h *completion) uintptr {
	n := atomic.AddInt32(&h.refs, -1)
	if n == 0 {
		handlers.Delete(h)
	}
	return uintptr(n)
}
func completeHandler(h *completion, op uintptr) uintptr {
	select {
	case h.ready <- struct{}{}:
	default:
	}
	return 0
}
func processClient(hwnd uintptr) *wca.IAudioClient {
	var pid uint32
	getPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return nil
	}
	proc := syscall.NewLazyDLL("Mmdevapi.dll").NewProc("ActivateAudioInterfaceAsync")
	if proc.Find() != nil {
		return nil
	}
	h := &completion{&completionTable, 1, make(chan struct{}, 1)}
	handlers.Store(h, true)
	defer releaseHandler(h)
	params := &[3]uint32{1, pid, 0}
	// PROPVARIANT with VT_BLOB containing AUDIOCLIENT_ACTIVATION_PARAMS.
	blob := &struct {
		vt, size uint64
		data     *[3]uint32
	}{65, 12, params}
	var op *ole.IUnknown
	hr, _, _ := proc.Call(uintptr(unsafe.Pointer(syscall.StringToUTF16Ptr(`VAD\Process_Loopback`))), uintptr(unsafe.Pointer(wca.IID_IAudioClient)), uintptr(unsafe.Pointer(blob)), uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&op)))
	runtime.KeepAlive(blob)
	if int32(hr) < 0 || op == nil {
		return nil
	}
	defer op.Release()
	select {
	case <-h.ready:
	case <-time.After(4 * time.Second):
		return nil
	}
	var result int32
	var client *wca.IAudioClient
	table := *(**[4]uintptr)(unsafe.Pointer(op))
	hr, _, _ = syscall.SyscallN(table[3], uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(&result)), uintptr(unsafe.Pointer(&client)))
	if int32(hr) < 0 || result < 0 {
		return nil
	}
	return client
}
