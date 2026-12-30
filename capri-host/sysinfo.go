package main

import (
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

func detectGPUs() []GPU { return append(nvidiaGPUs(), otherGPUs()...) }

// containerGPU reports whether there is a card a container can be given.
func containerGPU(gpus []GPU) bool {
	return slices.ContainsFunc(gpus, func(g GPU) bool { return !g.NoContainer })
}

func nvidiaGPUs() []GPU {
	out := []GPU{}
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return out
	}
	s, err := cliOutput(6*time.Second, "nvidia-smi", "--query-gpu=name,memory.total,driver_version,compute_cap", "--format=csv,noheader,nounits")
	if err != nil { // an old driver doesn't know the last one
		if s, err = cliOutput(6*time.Second, "nvidia-smi", "--query-gpu=name,memory.total,driver_version", "--format=csv,noheader,nounits"); err != nil {
			return out
		}
	}
	return readCards(s)
}

func readCards(s string) []GPU {
	out := []GPU{}
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Split(l, ","); len(f) >= 2 {
			g := GPU{Name: strings.TrimSpace(f[0])}
			g.MemoryMB, _ = strconv.Atoi(strings.TrimSpace(f[1]))
			if len(f) > 2 {
				g.driver = strings.TrimSpace(f[2])
			}
			if len(f) > 3 {
				g.compute, _ = strconv.ParseFloat(strings.TrimSpace(f[3]), 64)
			}
			out = append(out, g)
		}
	}
	return out
}

func hostInfo() (HostInfo, string) {
	rts, engine := detectRuntimes()
	return HostInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, CPUs: runtime.NumCPU(), MemoryMB: totalMemoryMB(), GPUs: detectGPUs(), Runtimes: rts, Transfer: 1}, engine
}
