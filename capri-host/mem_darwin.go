package main

import "golang.org/x/sys/unix"

func totalMemoryMB() int { n, _ := unix.SysctlUint64("hw.memsize"); return int(n >> 20) }
