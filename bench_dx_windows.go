//go:build benchmark

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var ui = syscall.NewLazyDLL("user32.dll")
var hwnd, swap, ctx uintptr
var clockBuffer uintptr

func shader(dev uintptr, entry string, index int) uintptr {
	var blob, msg, out uintptr
	hr, _, _ := syscall.NewLazyDLL("d3dcompiler_47.dll").NewProc("D3DCompile").Call(uintptr(unsafe.Pointer(syscall.StringBytePtr(scene))), uintptr(len(scene)), 0, 0, 0, uintptr(unsafe.Pointer(syscall.StringBytePtr(entry))), uintptr(unsafe.Pointer(syscall.StringBytePtr(entry+"_5_0"))), 0, 0, uintptr(unsafe.Pointer(&blob)), uintptr(unsafe.Pointer(&msg)))
	checkHR(hr)
	defer com(blob, 2)
	checkHR(com(dev, index, com(blob, 3), com(blob, 4), 0, uintptr(unsafe.Pointer(&out))))
	return out
}
func graphics() {
	ui.NewProc("SetProcessDPIAware").Call()
	adapter := gpu()
	defer com(adapter, 2)
	hwnd, _, _ = ui.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(wide("STATIC"))), uintptr(unsafe.Pointer(wide("PlayItBack Benchmark"))), 0x10ca0000, 12, 12, 1152, 680, 0, 0, 0, 0)
	if hwnd == 0 {
		panic("Window creation failed")
	}
	ui.NewProc("SetForegroundWindow").Call(hwnd)
	// DXGI_SWAP_CHAIN_DESC, x64 layout. Fixed 1920x1080 render resolution.
	desc := struct {
		Fields [12]uint32
		Window uintptr
		Rest   [4]uint32
	}{[12]uint32{1920, 1080, 0, 1, 28, 0, 0, 1, 0, 32, 2, 0}, hwnd, [4]uint32{1, 0, 0, 0}}
	var dev, buf, view uintptr
	hr, _, _ := syscall.NewLazyDLL("d3d11.dll").NewProc("D3D11CreateDeviceAndSwapChain").Call(adapter, 0, 0, 0, 0, 0, 7, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&swap)), uintptr(unsafe.Pointer(&dev)), 0, uintptr(unsafe.Pointer(&ctx)))
	checkHR(hr)
	texture := syscall.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
	checkHR(com(swap, 9, 0, uintptr(unsafe.Pointer(&texture)), uintptr(unsafe.Pointer(&buf))))
	checkHR(com(dev, 9, buf, 0, uintptr(unsafe.Pointer(&view))))
	com(ctx, 33, 1, uintptr(unsafe.Pointer(&view)), 0)
	vp := [6]float32{0, 0, 1920, 1080, 0, 1}
	com(ctx, 44, 1, uintptr(unsafe.Pointer(&vp)))
	com(ctx, 24, 4)
	// Dynamic 16-byte vertex shader constant buffer, CPU write access.
	clockDesc := [6]uint32{16, 2, 4, 0x10000, 0, 0}
	checkHR(com(dev, 3, uintptr(unsafe.Pointer(&clockDesc)), 0, uintptr(unsafe.Pointer(&clockBuffer))))
	com(ctx, 7, 0, 1, uintptr(unsafe.Pointer(&clockBuffer)))
	com(ctx, 11, shader(dev, "vs", 12), 0, 0)
	com(ctx, 9, shader(dev, "ps", 15), 0, 0)
}

var peek = ui.NewProc("PeekMessageW")
var dispatch = ui.NewProc("DispatchMessageW")
var focus = ui.NewProc("GetForegroundWindow")
var escape = ui.NewProc("GetAsyncKeyState")

func draw(ms int64) {
	var msg [8]uintptr
	for {
		v, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
		if v == 0 {
			break
		}
		dispatch.Call(uintptr(unsafe.Pointer(&msg)))
	}
	key, _, _ := escape.Call(27)
	w, _, _ := focus.Call()
	if key&0x8000 != 0 || w != hwnd {
		panic("Stopped because Escape was pressed or focus changed.")
	}
	// ID3D11DeviceContext::Draw uses SV_VertexID. Slot 12 is DrawIndexed.
	var mapped struct {
		Data       *[4]float32
		Row, Depth uint32
	}
	// WRITE_DISCARD lets the GPU finish the preceding frame independently.
	checkHR(com(ctx, 14, clockBuffer, 0, 4, 0, uintptr(unsafe.Pointer(&mapped))))
	*mapped.Data = [4]float32{float32(ms) * 0.001}
	com(ctx, 15, clockBuffer, 0)
	com(ctx, 13, 3, 0)
	hr := com(swap, 8, 0, 0)
	if hr != 0 {
		panic(fmt.Sprintf("Presentation interrupted (0x%x)", hr))
	}
}
