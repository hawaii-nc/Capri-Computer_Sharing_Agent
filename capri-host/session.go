package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"time"
)

type identity struct {
	cert tls.Certificate
	fp   string
}

type pairing struct {
	commit      string
	nHost       []byte
	Code        string `json:"code"`
	mine, their bool
}

// Session is one encrypted connection to one Pi. The host dials the Pi over TCP and
// then takes the TLS server role, so this computer never opens a listening port.
type Session struct {
	app      *App
	fp       string
	addr     string
	name     string
	computer string
	conn     *Conn
	raw      net.Conn
	paired   bool
	pair     *pairing
	thinking bool
	offers   map[string]int64 // files Capri is sending, by hash
	away     bool             // came over Tailscale
	done     chan struct{}
	once     sync.Once
	ctx      context.Context
	cancel   context.CancelFunc
}

func (s *Session) Close() { s.once.Do(func() { close(s.done); s.cancel(); s.raw.Close() }) }
func (s *Session) closed() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (a *App) tlsConfig() *tls.Config {
	return &tls.Config{Certificates: []tls.Certificate{a.id.cert}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert, SessionTicketsDisabled: true, NextProtos: []string{"capri/1"},
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) != 1 {
				return errors.New("expected exactly one device certificate")
			}
			return nil
		}}
}

// dial connects to a Pi and serves the session until it ends.
func (a *App) dial(addr string, timeout time.Duration) error {
	raw, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return err
	}
	return a.serve(raw, addr, "")
}

// serve runs one connection. only, if given, is the one key that is answered: over Tailscale nobody new can pair.
func (a *App) serve(raw net.Conn, addr, only string) error {
	defer raw.Close()
	if t, ok := raw.(*net.TCPConn); ok {
		t.SetNoDelay(true)
	}
	tc := tls.Server(raw, a.tlsConfig())
	raw.SetDeadline(time.Now().Add(8 * time.Second))
	if err := tc.Handshake(); err != nil {
		return err
	}
	if tc.ConnectionState().NegotiatedProtocol != "capri/1" {
		return errors.New("not a Capri")
	}
	raw.SetDeadline(time.Time{})
	s := &Session{app: a, addr: addr, raw: raw, fp: fingerprint(tc.ConnectionState().PeerCertificates[0].Raw), conn: &Conn{r: bufio.NewReaderSize(tc, 64<<10), w: tc}, done: make(chan struct{}), offers: map[string]int64{}, away: only != ""}
	if only != "" && s.fp != only {
		return errors.New("not the Capri this was set up with")
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	defer s.Close()
	raw.SetReadDeadline(time.Now().Add(10 * time.Second))
	m, err := readFrame(s.conn.r, 0)
	if err != nil {
		return err
	}
	var h Hello
	if m.Type != "hello" || json.Unmarshal(m.Body, &h) != nil {
		return errors.New("expected hello")
	}
	s.name, s.computer = clip(h.Name, 40), clip(h.Computer, 40)
	a.mu.Lock()
	if a.stopped || a.sessions[s.fp] != nil {
		a.mu.Unlock()
		return errors.New("already connected or stopped")
	}
	_, s.paired = a.cfg.Trusted[s.fp]
	a.sessions[s.fp] = s
	a.mu.Unlock()
	defer a.sessionEnded(s)
	if err := s.conn.Send("hello.ok", m.ID, HelloOK{Name: a.name, Software: "capri-host " + Version, Paired: s.paired}, nil); err != nil {
		return err
	}
	if s.paired {
		a.audit.Log("connect", map[string]any{"address": addr}, "%s connected over an encrypted link.", s.name)
		s.conn.Send("host.info", "", a.info, nil)
	} else {
		a.audit.Log("seen", map[string]any{"address": addr, "key": s.fp[:16]}, "Found a Capri this computer hasn't paired with.")
		a.mu.Lock()
		ask := !a.declined[s.fp] && !a.stopped
		a.mu.Unlock()
		if ask { // the owner gets the question without having to go looking for it
			if err := s.invite(); err != nil {
				return err
			}
		}
	}
	quiet := 15 * time.Second
	if s.away {
		quiet = 90 * time.Second // on a slow line our questions wait behind the files being sent
	}
	s.conn.mu.Lock()
	s.conn.sent = func() { raw.SetReadDeadline(time.Now().Add(quiet)) }
	s.conn.mu.Unlock()
	go func() {
		t := time.NewTicker(4 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.done:
				return
			case <-t.C:
				if s.conn.Send("ping", "", map[string]any{}, nil) != nil {
					s.Close()
					return
				}
			}
		}
	}()
	for {
		raw.SetReadDeadline(time.Now().Add(quiet))
		limit := int64(0) // strangers may not send attachments
		if s.paired {
			limit = maxBlob
		}
		m, err := readFrame(&progressReader{s.conn.r, raw, quiet}, limit)
		if err != nil {
			return err
		}
		if err := s.handle(m); err != nil {
			s.conn.Send("error", m.ID, map[string]any{"message": err.Error()}, nil)
		}
	}
}

// progressReader extends the deadline while a large message is still arriving.
type progressReader struct {
	r     *bufio.Reader
	raw   net.Conn
	quiet time.Duration
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.raw.SetReadDeadline(time.Now().Add(p.quiet))
	}
	return n, err
}

func (a *App) sessionEnded(s *Session) {
	s.Close()
	a.mu.Lock()
	if a.sessions[s.fp] == s {
		delete(a.sessions, s.fp)
	}
	var end []string
	var kill []*JobView
	for id, g := range a.grants {
		if g.Device == s.fp && !g.Reconnect {
			end = append(end, id)
		}
	}
	for _, j := range a.jobs {
		if j.active() && j.grant.Device == s.fp && j.grant.Reconnect {
			j.stopWhy = "Capri was unplugged"
			kill = append(kill, j)
		}
	}
	stopped := a.stopped
	a.mu.Unlock()
	if s.paired && !stopped {
		a.audit.Log("disconnect", nil, "%s disconnected.", s.name)
	}
	for _, id := range end {
		a.revoke(id, "Capri was unplugged")
	}
	for _, j := range kill { // the permission survives, the job does not: nothing runs unattended
		if j.proc != nil {
			j.proc.Kill()
		}
	}
	a.changed()
}

func (s *Session) handle(m Msg) error {
	a := s.app
	switch m.Type {
	case "ping":
		return s.conn.Send("pong", m.ID, map[string]any{}, nil)
	case "pong":
		return nil
	case "pair.start", "pair.reveal", "pair.confirm", "pair.cancel":
		return s.handlePair(m)
	}
	if !s.paired {
		return errors.New("pair first")
	}
	switch m.Type {
	case "away.offer":
		var b struct {
			Addr string `json:"addr"`
		}
		json.Unmarshal(m.Body, &b)
		return a.awayOffer(s, b.Addr)
	case "file.offer", "file.part", "file.done":
		return s.handleFile(m)
	case "status":
		var b struct {
			Thinking bool `json:"thinking"`
		}
		json.Unmarshal(m.Body, &b)
		a.mu.Lock()
		s.thinking = b.Thinking
		a.mu.Unlock()
		a.changed()
		return nil
	case "grant.request":
		var r GrantRequest
		if err := json.Unmarshal(m.Body, &r); err != nil {
			return err
		}
		go func() { s.conn.Send("grant.result", m.ID, a.handleGrantRequest(s, r), nil) }()
		return nil
	case "grant.release":
		var b struct {
			GrantID string `json:"grant_id"`
		}
		json.Unmarshal(m.Body, &b)
		a.mu.Lock()
		g := a.grants[b.GrantID]
		ok := g != nil && g.Device == s.fp
		a.mu.Unlock()
		if ok {
			go a.revoke(b.GrantID, "Capri is done with it")
		}
		return nil
	case "job.submit":
		var j JobSubmit
		if err := json.Unmarshal(m.Body, &j); err != nil {
			return err
		}
		if len(m.Data) > 0 {
			var b struct {
				SHA256 string `json:"sha256"`
			}
			json.Unmarshal(m.Body, &b)
			if b.SHA256 != sum(m.Data) {
				return errors.New("the job files were damaged on the way")
			}
		}
		if err := a.startJob(s, j, m.Data); err != nil {
			a.audit.Log("job.refused", nil, "Refused a job from %s: %v.", s.name, err)
			return s.conn.Send("job.rejected", m.ID, map[string]any{"job_id": j.JobID, "reason": err.Error()}, nil)
		}
		return s.conn.Send("job.accepted", m.ID, map[string]any{"job_id": j.JobID}, nil)
	case "job.cancel":
		var b struct {
			JobID string `json:"job_id"`
		}
		json.Unmarshal(m.Body, &b)
		a.stopJob(b.JobID, s.fp, "Capri cancelled it")
		return nil
	case "patch.collect":
		var b struct {
			GrantID string `json:"grant_id"`
			JobID   string `json:"job_id"`
		}
		json.Unmarshal(m.Body, &b)
		go func() {
			p, err := a.collectPatch(s, b.GrantID, b.JobID)
			if err != nil {
				s.conn.Send("error", m.ID, map[string]any{"message": err.Error()}, nil)
				return
			}
			s.conn.Send("patch.result", m.ID, map[string]any{"patch_id": p.ID, "changes": p.Changes}, []byte(p.Diff))
		}()
		return nil
	case "model.chat":
		var c ModelChat
		if err := json.Unmarshal(m.Body, &c); err != nil {
			return err
		}
		a.mu.Lock()
		g := a.grants[c.GrantID]
		ok := !a.stopped && g != nil && g.Device == s.fp && g.Limits.Model
		a.mu.Unlock()
		if !ok {
			return errors.New("using your local AI model was not approved")
		}
		go func() {
			t := time.Now()
			out, err := a.chat(s.ctx, c)
			if err != nil {
				a.audit.Log("model", nil, "Capri asked your local model %s, which failed: %v", c.Model, err)
				s.conn.Send("error", m.ID, map[string]any{"message": err.Error()}, nil)
				return
			}
			n := 0
			for _, x := range c.Messages {
				n += len(x.Content)
			}
			a.audit.Log("model", map[string]any{"sent_chars": n, "returned_chars": len(out)}, "Capri used your local model %s for %.0f seconds.", c.Model, time.Since(t).Seconds())
			s.conn.Send("model.result", m.ID, map[string]any{"content": out}, nil)
		}()
		return nil
	case "pair.forgotten":
		a.audit.Log("pair.forgot", nil, "%s forgot this computer.", s.name)
		a.mu.Lock()
		a.declined[s.fp] = true // or it would ask to connect again a second later
		delete(a.cfg.Trusted, s.fp)
		a.cfg.save()
		a.mu.Unlock()
		s.Close()
		return nil
	}
	return errors.New("unknown message " + clip(m.Type, 40))
}

func (a *App) stopJob(id, fp, why string) {
	a.mu.Lock()
	var hit *JobView
	for _, j := range a.jobs {
		if j.ID == id && j.active() && (fp == "" || j.grant.Device == fp) {
			j.stopWhy, hit = why, j
		}
	}
	a.mu.Unlock()
	if hit != nil && hit.proc != nil {
		hit.proc.Kill()
	}
}

// ---- pairing ----

// invite starts pairing: by itself for a Capri the host has just found, or when the owner presses the button.
// Nothing is paired until the owner allows it.
func (s *Session) invite() error {
	a := s.app
	a.mu.Lock()
	if s.paired {
		a.mu.Unlock()
		return errors.New("already paired")
	}
	delete(a.declined, s.fp)
	if s.pair != nil { // starting over would cross with the messages already on their way
		a.mu.Unlock()
		return nil
	}
	s.pair = &pairing{}
	a.mu.Unlock()
	a.audit.Log("pair.start", nil, "Started connecting to a Capri at %s. Nothing is paired until you allow it.", s.addr)
	a.changed()
	return s.conn.Send("pair.invite", "", map[string]any{}, nil)
}

func (s *Session) handlePair(m Msg) error {
	a := s.app
	a.mu.Lock()
	p := s.pair
	a.mu.Unlock()
	if p == nil || s.paired {
		return errors.New("pairing was not started on the host")
	}
	switch m.Type {
	case "pair.start":
		var b struct {
			Commit string `json:"commit"`
		}
		if json.Unmarshal(m.Body, &b) != nil || len(b.Commit) != 64 || p.commit != "" {
			return errors.New("bad pairing message")
		}
		n := make([]byte, 32)
		if _, err := rand.Read(n); err != nil {
			return err
		}
		p.commit, p.nHost = b.Commit, n
		return s.conn.Send("pair.nonce", m.ID, map[string]any{"nonce": hex.EncodeToString(n)}, nil)
	case "pair.reveal":
		var b struct {
			Nonce string `json:"nonce"`
		}
		json.Unmarshal(m.Body, &b)
		n, err := hex.DecodeString(b.Nonce)
		if err != nil || len(n) != 32 || p.nHost == nil || p.Code != "" || subtle.ConstantTimeCompare([]byte(pairCommit(s.fp, a.id.fp, n)), []byte(p.commit)) != 1 {
			s.cancelPair("the pairing check failed")
			return errors.New("pairing check failed")
		}
		a.mu.Lock()
		p.Code = pairCode(s.fp, a.id.fp, n, p.nHost)
		a.mu.Unlock()
		a.changed()
		a.askOwner(s)
		return nil
	case "pair.confirm":
		if p.Code == "" {
			return errors.New("too early")
		}
		a.mu.Lock()
		p.their = true
		a.mu.Unlock()
		return s.finishPair()
	case "pair.cancel":
		s.cancelPair("it was cancelled on Capri's side")
	}
	return nil
}
func (s *Session) confirmPair() error {
	s.app.mu.Lock()
	p := s.pair
	if p == nil || p.Code == "" {
		s.app.mu.Unlock()
		return errors.New("no code to confirm")
	}
	p.mine = true
	s.app.mu.Unlock()
	if err := s.conn.Send("pair.confirm", "", map[string]any{}, nil); err != nil {
		return err
	}
	return s.finishPair()
}
func (s *Session) finishPair() error {
	a := s.app
	a.mu.Lock()
	if s.pair == nil || !s.pair.mine || !s.pair.their {
		a.mu.Unlock()
		a.changed()
		return nil
	}
	s.pair, s.paired = nil, true
	a.cfg.Trusted[s.fp] = Device{Name: s.name, PairedAt: time.Now().Format(time.RFC3339)}
	err := a.cfg.save()
	a.mu.Unlock()
	a.audit.Log("pair.done", map[string]any{"key": s.fp[:16]}, "Paired with %s. It can now ask for permission, and nothing more.", s.name)
	s.conn.Send("pair.done", "", map[string]any{}, nil)
	s.conn.Send("host.info", "", a.info, nil)
	return err
}
func (s *Session) cancelPair(why string) {
	s.app.mu.Lock()
	s.app.declined[s.fp] = true // don't ask again until the owner presses the button, or the app restarts
	s.pair = nil
	s.app.mu.Unlock()
	s.app.audit.Log("pair.cancel", nil, "Pairing stopped: %s.", why)
	s.conn.Send("pair.cancel", "", map[string]any{}, nil)
}
