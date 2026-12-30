package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func totalMemoryMB() int {
	var m struct {
		Length, Load                                                                   uint32
		TotalPhys, AvailPhys, TotalPage, AvailPage, TotalVirt, AvailVirt, AvailExtVirt uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	return int(m.TotalPhys >> 20)
}
