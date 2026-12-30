//go:build windows

package main

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Intel and AMD cards, from Windows' list of display adapters. Containers cannot use them; the safety box can.
func otherGPUs() []GPU {
	const class = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, class, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	out := []GPU{}
	for _, n := range names {
		s, err := registry.OpenKey(registry.LOCAL_MACHINE, class+`\`+n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		desc, _, _ := s.GetStringValue("DriverDesc")
		mem, _, _ := s.GetIntegerValue("HardwareInformation.qwMemorySize")
		s.Close()
		if strings.Contains(desc, "Intel") || strings.Contains(desc, "AMD") || strings.Contains(desc, "Radeon") {
			out = append(out, GPU{Name: desc, MemoryMB: int(mem >> 20), NoContainer: true})
		}
	}
	return out
}
