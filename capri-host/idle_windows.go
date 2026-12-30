//go:build windows

package main

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// userIdle is how long ago someone last used the keyboard or mouse. If Windows won't say, assume just now.
func userIdle() time.Duration {
	in := struct{ size, tick uint32 }{size: 8}
	if ok, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&in))); ok == 0 {
		return 0
	}
	now, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount").Call()
	return time.Duration(uint32(now)-in.tick) * time.Millisecond
}

// freeSpace is how many bytes the owner has left on the disk dir is on; 0 means unknown.
func freeSpace(dir string) int64 {
	var free uint64
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil || windows.GetDiskFreeSpaceEx(p, &free, nil, nil) != nil {
		return 0
	}
	return int64(free)
}
