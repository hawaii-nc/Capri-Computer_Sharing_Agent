//go:build !windows

package main

import "time"

func userIdle() time.Duration { return 0 }

func freeSpace(string) int64 { return 0 }
