package main

// Finding the Pi, in this order: USB cable, local network (mDNS), typed address.
// The host only ever dials out. It does not listen or announce itself.

import (
	"context"
	"io"
	"log"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/libp2p/zeroconf/v2"
)

// Address of the Pi end of the cable: rpi-usb-gadget's shared mode, and capri's own gadget script.
var usbAddrs = []string{"10.12.194.1", "10.55.0.1"}

func onSameSubnet(ip net.IP) bool {
	as, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range as {
		if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
			if ones, _ := n.Mask.Size(); ones >= 24 {
				return true
			}
		}
	}
	return false
}

func (a *App) discover(ctx context.Context, mdns bool) {
	log.SetOutput(io.Discard) // the mDNS library logs harmless noise
	var mu sync.Mutex
	busy := map[string]bool{}
	try := func(addr string) {
		a.mu.Lock()
		skip := a.stopped
		for _, s := range a.sessions {
			skip = skip || s.addr == addr
		}
		a.mu.Unlock()
		mu.Lock()
		defer mu.Unlock()
		if skip || busy[addr] {
			return
		}
		busy[addr] = true
		go func() {
			a.dial(addr, 1500*time.Millisecond)
			time.Sleep(time.Second)
			mu.Lock()
			delete(busy, addr)
			mu.Unlock()
		}()
	}
	if mdns {
		go func() {
			for ctx.Err() == nil {
				c, cancel := context.WithTimeout(ctx, 12*time.Second)
				found := make(chan *zeroconf.ServiceEntry, 8)
				go func() {
					for e := range found {
						for _, ip := range e.AddrIPv4 {
							try(net.JoinHostPort(ip.String(), strconv.Itoa(e.Port)))
						}
					}
				}()
				zeroconf.Browse(c, "_capri._tcp", "local.", found)
				<-c.Done()
				cancel()
			}
		}()
	}
	t := time.NewTicker(1500 * time.Millisecond)
	defer t.Stop()
	for {
		for _, u := range usbAddrs {
			if onSameSubnet(net.ParseIP(u)) {
				try(net.JoinHostPort(u, strconv.Itoa(DefaultPort)))
			}
		}
		a.mu.Lock()
		manual := append([]string(nil), a.cfg.Addresses...)
		a.mu.Unlock()
		for _, m := range manual {
			try(m)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
