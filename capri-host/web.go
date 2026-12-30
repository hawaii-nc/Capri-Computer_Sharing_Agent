package main

// The consent screen. Served only on this computer's loopback address, behind a
// random token, with checks that stop other websites from driving it.

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

//go:embed ui
var uiFS embed.FS

type Web struct {
	app   *App
	token string
	host  string
	quit  func()
}

func startWeb(a *App, port int, quit func()) (*Web, error) {
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		return nil, err
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	w := &Web{app: a, token: hex.EncodeToString(b), host: l.Addr().String(), quit: quit}
	sub, _ := fs.Sub(uiFS, "ui")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(sub))
	mux.HandleFunc("GET /api/state", func(rw http.ResponseWriter, r *http.Request) { json.NewEncoder(rw).Encode(a.snapshot()) })
	mux.HandleFunc("GET /api/events", w.events)
	mux.HandleFunc("GET /api/folders", w.folders)
	mux.HandleFunc("GET /api/audit", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Disposition", `attachment; filename="capri-audit.jsonl"`)
		http.ServeFile(rw, r, a.audit.path)
	})
	mux.HandleFunc("GET /api/patch/{id}", func(rw http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, p := range a.patches {
			if p.ID == r.PathValue("id") {
				rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
				rw.Header().Set("Content-Disposition", `attachment; filename="capri.patch"`)
				rw.Write([]byte(p.Diff))
			}
		}
	})
	mux.HandleFunc("POST /api/do", w.do)
	srv := &http.Server{Handler: w.guard(mux), ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(l)
	return w, nil
}

func (w *Web) URL() string { return "http://" + w.host + "/?t=" + w.token }

func (w *Web) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		h := rw.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		if r.Host != w.host { // blocks DNS rebinding
			http.Error(rw, "wrong address", http.StatusForbidden)
			return
		}
		same := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(w.token)) == 1 }
		if t := r.URL.Query().Get("t"); t != "" && same(t) {
			http.SetCookie(rw, &http.Cookie{Name: "capri", Value: w.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(rw, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie("capri")
		if err != nil || !same(c.Value) {
			http.Error(rw, "Open this page from the Capri tray icon or the link printed when Capri started.", http.StatusForbidden)
			return
		}
		if r.Method == "POST" && (r.Header.Get("Origin") != "http://"+w.host || r.Header.Get("X-Capri") != "1") {
			http.Error(rw, "blocked", http.StatusForbidden)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

func (w *Web) events(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "text/event-stream")
	ch := make(chan struct{}, 1)
	w.app.mu.Lock()
	w.app.subs[ch] = true
	w.app.mu.Unlock()
	defer func() { w.app.mu.Lock(); delete(w.app.subs, ch); w.app.mu.Unlock() }()
	ch <- struct{}{}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			b, _ := json.Marshal(w.app.snapshot())
			if _, err := fmt.Fprintf(rw, "data: %s\n\n", b); err != nil {
				return
			}
			rw.(http.Flusher).Flush()
			time.Sleep(120 * time.Millisecond)
		case <-time.After(15 * time.Second):
			fmt.Fprint(rw, ": keepalive\n\n")
			rw.(http.Flusher).Flush()
		}
	}
}

func (a *App) snapshot() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	var tail *TailStatus
	if a.tail != nil {
		t := a.tail.Status()
		tail = &t
	}
	st, text, prog := a.capriState()
	ss := []map[string]any{}
	for _, s := range a.sessions {
		m := map[string]any{"fp": s.fp, "name": s.name, "computer": s.computer, "addr": s.addr, "paired": s.paired, "away": s.away}
		if s.pair != nil {
			m["pairing"] = map[string]any{"code": s.pair.Code, "mine": s.pair.mine, "their": s.pair.their}
		}
		ss = append(ss, m)
	}
	slices.SortFunc(ss, func(x, y map[string]any) int { return strings.Compare(x["fp"].(string), y["fp"].(string)) })
	gs := []Grant{}
	for _, g := range a.grants {
		gs = append(gs, Grant{ID: g.ID, Device: g.Device, Purpose: g.Purpose, Limits: g.Limits, ExpiresAt: g.ExpiresAt, Reconnect: g.Reconnect, Folder: g.Folder, Skipped: g.Skipped, ByRules: g.ByRules})
	}
	js := []JobView{}
	for _, j := range a.jobs {
		c := *j
		c.grant, c.proc = nil, nil
		c.Log = slices.Clone(j.Log)
		js = append(js, c)
	}
	slices.Reverse(js)
	ps := []map[string]any{}
	for _, p := range slices.Backward(a.patches) {
		ps = append(ps, map[string]any{"id": p.ID, "folder": p.Folder, "diff": p.Diff, "changes": p.Changes, "state": p.State})
	}
	var pend *Pending
	if a.pending != nil {
		c := *a.pending
		pend = &c
	}
	return map[string]any{"version": Version, "capri": map[string]any{"state": st, "text": text, "progress": prog}, "stopped": a.stopped, "sessions": ss, "pending": pend, "grants": gs, "jobs": js,
		"patches": ps, "info": a.info, "trusted": maps.Clone(a.cfg.Trusted), "can_rule": boxAvailable, "offers": maps.Clone(a.offers), "away": a.cfg.Away, "tail": tail, "addresses": a.cfg.Addresses, "audit": a.audit.Tail(80), "audit_path": a.audit.path}
}

// folders lists folder names only, for the picker. It never reads files.
func (w *Web) folders(rw http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p, _ = os.UserHomeDir()
	}
	p, _ = filepath.Abs(p)
	es, err := os.ReadDir(p)
	names := []string{}
	for _, e := range es {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	out := map[string]any{"path": p, "parent": filepath.Dir(p), "names": names, "sep": string(filepath.Separator)}
	if err != nil {
		out["error"] = "That folder can't be opened."
	}
	if _, err := checkWorkspaceChoice(p); err != nil {
		out["refused"] = err.Error()
	}
	json.NewEncoder(rw).Encode(out)
}

func (w *Web) do(rw http.ResponseWriter, r *http.Request) {
	a := w.app
	var b struct {
		Action   string   `json:"action"`
		ID       string   `json:"id"`
		Address  string   `json:"address"`
		Yes      bool     `json:"yes"`
		Decision Decision `json:"decision"`
		Rules    Rules    `json:"rules"`
	}
	r.Body = http.MaxBytesReader(rw, r.Body, 64<<10)
	err := json.NewDecoder(r.Body).Decode(&b)
	if err == nil {
		a.mu.Lock()
		s := a.sessions[b.ID]
		a.mu.Unlock()
		switch b.Action {
		case "decide":
			a.mu.Lock()
			p := a.pending
			a.mu.Unlock()
			if p == nil || p.ID != b.Decision.ID {
				err = errors.New("that request is gone")
			} else {
				if !b.Decision.Approve {
					a.mu.Lock()
					p.refused = true
					a.mu.Unlock()
				}
				select {
				case p.answered <- b.Decision:
				default:
				}
			}
		case "pair", "pair.yes", "pair.no":
			if s == nil {
				err = errors.New("that Capri is not connected")
			} else if b.Action == "pair" {
				err = s.invite()
			} else if b.Action == "pair.yes" {
				err = s.confirmPair()
			} else {
				s.cancelPair("you said no")
			}
		case "tools.remove":
			err = a.removeTools()
		case "forget":
			a.forget(b.ID)
		case "revoke":
			a.byHand(b.ID, "")
			a.revoke(b.ID, "you ended it")
		case "job.stop":
			a.byHand("", b.ID)
			a.stopJob(b.ID, "", "you stopped it")
		case "away":
			err = a.setAway(b.ID, b.Yes)
		case "rules":
			err = a.setRules(b.ID, b.Rules)
		case "job.pause":
			err = a.pauseJob(b.ID, b.Yes)
		case "patch":
			err = a.decidePatch(b.ID, b.Yes)
		case "stop":
			a.killSwitch()
		case "start":
			a.resumeFromStop()
		case "refresh":
			info, engine := hostInfo()
			info.Model = modelReachable(a.cfg.ModelURL)
			a.fillTools(&info)
			a.mu.Lock()
			a.info, a.engine = info, engine
			if p := a.pending; p != nil {
				req := p.Req
				go func() {
					m := missingImages(engine, req)
					a.mu.Lock()
					p.Missing = m
					a.mu.Unlock()
					a.changed()
				}()
			}
			for _, s := range a.sessions {
				if s.paired {
					go s.conn.Send("host.info", "", info, nil)
				}
			}
			a.mu.Unlock()
		case "address":
			err = a.setAddress(b.Address, b.Yes)
		case "quit":
			go func() { time.Sleep(200 * time.Millisecond); w.quit() }()
		default:
			err = errors.New("unknown action")
		}
	}
	a.changed()
	if err != nil {
		rw.WriteHeader(400)
		json.NewEncoder(rw).Encode(map[string]string{"error": err.Error()})
		return
	}
	rw.Write([]byte("{}"))
}

func (a *App) setAddress(addr string, add bool) error {
	addr = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(addr), "capri://"), "/")
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		h, p = strings.Trim(addr, "[]"), strconv.Itoa(DefaultPort)
	}
	if n, e := strconv.Atoi(p); h == "" || strings.ContainsAny(h, " /?#@") || e != nil || n < 1 || n > 65535 {
		return errors.New("that doesn't look like an address, for example 192.168.1.20")
	}
	addr = net.JoinHostPort(h, p)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Addresses = slices.DeleteFunc(a.cfg.Addresses, func(x string) bool { return x == addr })
	if add {
		a.cfg.Addresses = append(a.cfg.Addresses, addr)
	}
	return a.cfg.save()
}
