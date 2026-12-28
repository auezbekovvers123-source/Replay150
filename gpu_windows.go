package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var adapters []string
var renderer string
var nvidia, amdGPU bool

func wide(s string) *uint16 { return syscall.StringToUTF16Ptr(s) }
func checkHR(v uintptr) {
	if int32(v) < 0 {
		panic(fmt.Sprintf("DirectX error 0x%08x", uint32(v)))
	}
}

// Windows calls back into Go, which can move the stack. The directive keeps every
// variable whose address is passed on the heap, where it stays put.
//
//go:uintptrescapes
//go:uintptrescapes
func com(p uintptr, index int, args ...uintptr) uintptr {
	table := *(*uintptr)(unsafe.Pointer(p))
	f := *(*uintptr)(unsafe.Pointer(table + uintptr(index)*8))
	v, _, _ := syscall.SyscallN(f, append([]uintptr{p}, args...)...)
	return v
}
func gpu() uintptr {
	var factory, chosen uintptr
	iid := syscall.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	hr, _, _ := syscall.NewLazyDLL("dxgi.dll").NewProc("CreateDXGIFactory1").Call(uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	checkHR(hr)
	defer com(factory, 2)
	var max uint64
	for i := uintptr(0); i < 32; i++ {
		var a uintptr
		if int32(com(factory, 12, i, uintptr(unsafe.Pointer(&a)))) < 0 {
			break
		}
		var d struct {
			Name                       [128]uint16
			IDs                        [4]uint32
			VRAM, System, Shared, LUID uint64
			Flags                      uint32
			Pad                        [64]byte
		}
		checkHR(com(a, 10, uintptr(unsafe.Pointer(&d))))
		if d.Flags&2 == 0 {
			name := syscall.UTF16ToString(d.Name[:])
			nvidia = nvidia || d.IDs[0] == 0x10de
			amdGPU = amdGPU || d.IDs[0] == 0x1002
			adapters = append(adapters, name)
			if chosen == 0 || d.VRAM > max {
				if chosen != 0 {
					com(chosen, 2)
				}
				chosen, max, renderer = a, d.VRAM, name
				continue
			}
		}
		com(a, 2)
	}
	if chosen == 0 {
		panic("No hardware graphics adapter found")
	}
	return chosen
}
