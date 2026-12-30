package main

// Reaching Capri from another Wi-Fi. Both ends join the Capri owner's private Tailscale network from inside this
// program: nothing is installed, no network settings change, and only Capri's own link uses it. The host still only
// dials out, and the link inside is the same encrypted, paired one as at home.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tailscale.com/envknob"
	"tailscale.com/tsnet"
)

// TailStatus is what the pages show.
type TailStatus struct {
	State   string `json:"state"` // starting | login | approve | on | problem
	URL     string `json:"url,omitempty"`
	Addr    string `json:"addr,omitempty"`
	Expires int64  `json:"expires,omitempty"` // when Tailscale will want a new sign-in
	Error   string `json:"error,omitempty"`
}

type Tailnet struct {
	srv    *tsnet.Server
	dir    string
	ctx    context.Context
	cancel context.CancelFunc
	ready  chan struct{} // closed once Start has returned
	mu     sync.Mutex
	st     TailStatus
	notify func(TailStatus)
}

// openTailnet starts joining in the background and reports every change to notify.
func openTailnet(dir, name string, routerMapping bool, notify func(TailStatus)) *Tailnet {
	envknob.SetNoLogsNoSupport() // Tailscale's library would otherwise send its diagnostic log to Tailscale
	if !routerMapping {
		envknob.Setenv("TS_DISABLE_PORTMAPPER", "true") // do not ask the owner's router to open anything
	}
	t := &Tailnet{dir: dir, ready: make(chan struct{}), st: TailStatus{State: "starting"}, notify: notify}
	t.ctx, t.cancel = context.WithCancel(context.Background())
	quiet := func(string, ...any) {}
	t.srv = &tsnet.Server{Dir: dir, Hostname: name, Logf: quiet, UserLogf: quiet}
	go t.run()
	return t
}

func (t *Tailnet) set(s TailStatus) {
	t.mu.Lock()
	same := t.st == s
	t.st = s
	t.mu.Unlock()
	if !same && t.ctx.Err() == nil {
		t.notify(s)
	}
}

func (t *Tailnet) Status() TailStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.st
}

func (t *Tailnet) run() {
	err := os.MkdirAll(t.dir, 0o700)
	if err == nil {
		err = t.srv.Start()
	}
	close(t.ready)
	if err != nil {
		t.set(TailStatus{State: "problem", Error: err.Error()})
		return
	}
	lc, err := t.srv.LocalClient()
	if err != nil {
		t.set(TailStatus{State: "problem", Error: err.Error()})
		return
	}
	asked := time.Now()
	for t.ctx.Err() == nil {
		if st, err := lc.StatusWithoutPeers(t.ctx); err == nil {
			s := TailStatus{State: "starting"}
			switch st.BackendState {
			case "Running":
				s.State = "on"
				for _, ip := range st.TailscaleIPs {
					if ip.Is4() {
						s.Addr = ip.String()
					}
				}
				if st.Self != nil && st.Self.KeyExpiry != nil {
					s.Expires = st.Self.KeyExpiry.Unix()
				}
			case "NeedsMachineAuth":
				s.State = "approve"
			case "NeedsLogin":
				if s.URL = st.AuthURL; s.URL != "" {
					s.State = "login"
				} else if time.Since(asked) > 20*time.Second { // the sign-in ran out while running
					asked = time.Now()
					lc.StartLoginInteractive(t.ctx)
				}
			}
			t.set(s)
		}
		select {
		case <-t.ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

// Close leaves the network. With forget it also removes this computer from it and deletes what was saved.
func (t *Tailnet) Close(forget bool) {
	<-t.ready
	if forget {
		if lc, err := t.srv.LocalClient(); err == nil {
			c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			lc.Logout(c)
			cancel()
		}
	}
	t.cancel()
	t.srv.Close()
	if forget {
		for range 10 { // Windows holds on to files for a moment
			if os.RemoveAll(t.dir) == nil {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
}

// ---- on the borrowed computer ----

// Away is the one Capri the owner lets in from other networks.
type Away struct {
	Device string `json:"device"` // its key; nobody else is answered over Tailscale
	Addr   string `json:"addr"`
}

var tailRange = netip.MustParsePrefix("100.64.0.0/10")

func tailAddr(s string) (string, error) {
	ap, err := netip.ParseAddrPort(s)
	if err != nil || !tailRange.Contains(ap.Addr()) || ap.Port() == 0 {
		return "", errors.New("that is not a Tailscale address")
	}
	return ap.String(), nil
}

// awayOffer is a paired Capri saying where it can be reached. It changes nothing until the owner agrees.
func (a *App) awayOffer(s *Session, addr string) error {
	addr, err := tailAddr(addr)
	if err != nil {
		return err
	}
	a.mu.Lock()
	if w := a.cfg.Away; w != nil && w.Device == s.fp {
		if w.Addr != addr {
			a.cfg.Away = &Away{Device: s.fp, Addr: addr}
			a.cfg.save()
		}
	} else {
		a.offers[s.fp] = addr
	}
	t := a.tail
	a.mu.Unlock()
	if t != nil {
		a.tellTail(t.Status())
	}
	a.changed()
	return nil
}

// setAway is the owner's yes or no.
func (a *App) setAway(fp string, on bool) error {
	a.awayMu.Lock()
	defer a.awayMu.Unlock()
	a.mu.Lock()
	d, ok := a.cfg.Trusted[fp]
	addr, cur, t := a.offers[fp], a.cfg.Away, a.tail
	a.mu.Unlock()
	if !on {
		if cur == nil || cur.Device != fp {
			a.mu.Lock()
			delete(a.offers, fp)
			a.mu.Unlock()
			a.changed()
			return nil
		}
		a.mu.Lock()
		a.cfg.Away, a.tail = nil, nil
		err := a.cfg.save()
		var over []*Session
		for _, s := range a.sessions {
			if s.away {
				over = append(over, s)
			}
		}
		a.mu.Unlock()
		for _, s := range over {
			s.Close()
		}
		if t == nil {
			t = openTailnet(a.tailDir(), a.tailName(), false, func(TailStatus) {})
		}
		t.Close(true)
		a.audit.Log("away.off", nil, "You switched off reaching this computer from other networks.")
		return err
	}
	if !ok || addr == "" {
		return errors.New("that Capri is not offering this right now")
	}
	if cur != nil && cur.Device != fp {
		return errors.New("another Capri already uses this. Switch it off there first")
	}
	a.mu.Lock()
	a.cfg.Away = &Away{Device: fp, Addr: addr}
	delete(a.offers, fp)
	err := a.cfg.save()
	a.mu.Unlock()
	a.audit.Log("away.on", nil, "You let %s reach this computer from other networks, through its owner's private Tailscale network.", d.Name)
	a.startTail()
	return err
}

func (a *App) tailDir() string { return filepath.Join(a.dir, "tailscale") }

func (a *App) tailName() string {
	n := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(a.name))
	return strings.Trim("capri-"+n, "-")
}

func (a *App) startTail() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.Away != nil && a.tail == nil && !a.stopped {
		a.tail = openTailnet(a.tailDir(), a.tailName(), false, func(s TailStatus) { a.tellTail(s); a.changed() })
	}
}

func (a *App) stopTail() {
	a.mu.Lock()
	t := a.tail
	a.tail = nil
	a.mu.Unlock()
	if t != nil {
		t.Close(false)
	}
}

// tellTail passes the sign-in link to Capri, whose owner is the one who has to approve this computer.
func (a *App) tellTail(s TailStatus) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w := a.cfg.Away; w != nil {
		if x := a.sessions[w.Device]; x != nil && x.paired {
			go x.conn.Send("away.state", "", s, nil)
		}
	}
}

// dialAway tries the Capri on the private network while it is not reachable any other way.
func (a *App) dialAway(ctx context.Context) {
	for ctx.Err() == nil {
		a.mu.Lock()
		w, t := a.cfg.Away, a.tail
		idle := w != nil && t != nil && !a.stopped && a.sessions[w.Device] == nil
		a.mu.Unlock()
		if idle && t.Status().State == "on" {
			c, cancel := context.WithTimeout(ctx, 15*time.Second)
			raw, err := t.srv.Dial(c, "tcp", w.Addr)
			cancel()
			if err == nil {
				a.serve(raw, w.Addr, w.Device)
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
}

// ---- on Capri's own computer ----

// gateway lets the owner's borrowed computers reach Capri over the private network and passes each connection to
// Capri on this computer. It prints its state as lines of JSON and ends when its input closes.
func gateway(dir, to string) error {
	out := json.NewEncoder(os.Stdout)
	var mu sync.Mutex
	say := func(s TailStatus) { mu.Lock(); out.Encode(s); mu.Unlock() }
	say(TailStatus{State: "starting"})
	t := openTailnet(dir, "capri", true, say)
	go func() {
		<-t.ready
		l, err := t.srv.Listen("tcp", ":"+strconv.Itoa(DefaultPort))
		if err != nil {
			t.set(TailStatus{State: "problem", Error: err.Error()})
			return
		}
		slots := make(chan struct{}, 32)
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); relay(c, to) }()
			default:
				c.Close()
			}
		}
	}()
	in := bufio.NewScanner(os.Stdin)
	forget := false
	for in.Scan() {
		if forget = in.Text() == "forget"; forget {
			break
		}
	}
	t.Close(forget)
	return nil
}

func relay(c net.Conn, to string) {
	defer c.Close()
	d, err := net.DialTimeout("tcp", to, 5*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Capri is not answering:", err)
		return
	}
	defer d.Close()
	done := make(chan struct{}, 2)
	pass := func(dst, src net.Conn) { io.Copy(dst, src); done <- struct{}{} }
	go pass(d, c)
	go pass(c, d)
	<-done
}
