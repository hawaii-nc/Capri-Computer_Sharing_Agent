package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVectors(t *testing.T) {
	b, err := os.ReadFile("../capri-protocol/vectors/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Pairing []struct {
			FpPi   string `json:"fp_pi"`
			FpHost string `json:"fp_host"`
			NP     string `json:"nonce_pi"`
			NH     string `json:"nonce_host"`
			Commit string
			Code   string
		}
		OK []struct {
			Hex, Type, ID string
			Body          map[string]any
			Blob          string `json:"blob_sha256"`
		} `json:"frames_ok"`
		Bad    []struct{ Why, Hex string } `json:"frames_bad"`
		Unsafe []string                    `json:"unsafe_paths"`
		Safe   []string                    `json:"safe_paths"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	for _, p := range v.Pairing {
		a, _ := hex.DecodeString(p.NP)
		c, _ := hex.DecodeString(p.NH)
		if pairCommit(p.FpPi, p.FpHost, a) != p.Commit || pairCode(p.FpPi, p.FpHost, a, c) != p.Code {
			t.Error("pairing math differs from the Pi's")
		}
	}
	for _, f := range v.OK {
		raw, _ := hex.DecodeString(f.Hex)
		m, err := readFrame(bytes.NewReader(raw), maxBlob)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		json.Unmarshal(m.Body, &body)
		if m.Type != f.Type || m.ID != f.ID || !reflect.DeepEqual(body, f.Body) || sum(m.Data) != f.Blob {
			t.Errorf("frame %s decoded wrongly", f.Type)
		}
		if f.Type == "job.submit" {
			if _, err := readFrame(bytes.NewReader(raw), 0); err == nil {
				t.Error("strangers must not be able to send attachments")
			}
		}
	}
	for _, f := range v.Bad {
		raw, _ := hex.DecodeString(f.Hex)
		if _, err := readFrame(bytes.NewReader(raw), maxBlob); err == nil {
			t.Errorf("accepted a bad frame: %s", f.Why)
		}
	}
	for _, p := range v.Unsafe {
		if _, err := safeRel(p); err == nil {
			t.Errorf("accepted unsafe path %q", p)
		}
	}
	for _, p := range v.Safe {
		if _, err := safeRel(p); err != nil {
			t.Errorf("refused %q", p)
		}
	}
}

func FuzzReadFrame(f *testing.F) {
	ok, _ := encodeFrame(Msg{Type: "ping", ID: "x"})
	f.Add(ok)
	f.Fuzz(func(t *testing.T, b []byte) { readFrame(bytes.NewReader(b), 1<<16) })
}

func mkTar(hs ...*tar.Header) []byte {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, h := range hs {
		w.WriteHeader(h)
		w.Write(make([]byte, h.Size))
	}
	w.Close()
	return b.Bytes()
}

func TestUntarRefusesTricks(t *testing.T) {
	for name, hs := range map[string][]*tar.Header{
		"parent":   {{Name: "../evil", Size: 1, Mode: 0o644}},
		"absolute": {{Name: "/tmp/evil", Size: 1, Mode: 0o644}},
		"symlink":  {{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "/etc"}, {Name: "l/x", Size: 1, Mode: 0o644}},
		"hardlink": {{Name: "l", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"}},
		"device":   {{Name: "d", Typeflag: tar.TypeChar}},
		"too big":  {{Name: "big", Size: 2000, Mode: 0o644}},
	} {
		if err := untar(mkTar(hs...), t.TempDir(), 1000); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestResultsNeverFollowLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlink rights")
	}
	secret := t.TempDir()
	os.WriteFile(filepath.Join(secret, "s.txt"), []byte("SECRET"), 0o600)
	d := t.TempDir()
	os.Symlink(filepath.Join(secret, "s.txt"), filepath.Join(d, "file"))
	os.Symlink(secret, filepath.Join(d, "dir"))
	os.WriteFile(filepath.Join(d, "ok"), []byte("ok"), 0o600)
	b, n, err := tarDir(d, 1<<20)
	if err != nil || n != 1 || bytes.Contains(b, []byte("SECRET")) {
		t.Fatalf("n=%d err=%v", n, err)
	}
}

func TestContainerFlags(t *testing.T) {
	s := RunSpec{Name: "n", Image: imageBase, Argv: []string{"true"}, Dir: "/scratch/x", Lim: Limits{CPUs: 1.5, MemoryMB: 512}}
	a := strings.Join(containerArgs("docker", s, "none"), " ")
	for _, w := range []string{"--network none", "--read-only", "--cap-drop ALL", "--security-opt no-new-privileges", "--memory 512m", "--memory-swap 512m", "--cpus 1.50", "--pids-limit", "--user", "--pull never"} {
		if !strings.Contains(a, w) {
			t.Errorf("missing %s", w)
		}
	}
	if strings.Count(a, "--mount") != 1 || strings.Contains(a, "--privileged") || strings.Contains(a, "docker.sock") || strings.Contains(a, "--gpus") {
		t.Error("the job must see one folder and nothing else:", a)
	}
	s.GPU = true
	if !strings.Contains(strings.Join(containerArgs("docker", s, "none"), " "), "--gpus all") {
		t.Error("gpu flag missing")
	}
}

func TestScrubbedEnv(t *testing.T) {
	t.Setenv("AWS_SECRET_ACCESS_KEY", "x")
	t.Setenv("SSH_AUTH_SOCK", "x")
	for _, e := range scrubbedEnv("/w", nil) {
		if strings.HasPrefix(e, "AWS_") || strings.HasPrefix(e, "SSH_") {
			t.Error("leaked", e)
		}
	}
}

func TestLimitsNeverGrow(t *testing.T) {
	info := HostInfo{CPUs: 4, MemoryMB: 8000}
	req := Limits{Images: []string{"a"}, Network: []string{"ok.com"}}
	got, err := normalizeLimits(req, Limits{CPUs: 2, MemoryMB: 1024, DiskMB: 100, Minutes: 5, GPU: true, Model: true, Workspace: true, Images: []string{"b"}, Network: []string{"ok.com", "evil.com"}, Tier: "container"}, info)
	if err != nil || got.GPU || got.Model || got.Workspace || !slices.Equal(got.Images, []string{"a"}) || !slices.Equal(got.Network, []string{"ok.com"}) {
		t.Fatalf("%+v %v", got, err)
	}
	for _, bad := range []Limits{{CPUs: 99, MemoryMB: 1024, DiskMB: 100, Minutes: 5, Tier: "container"}, {CPUs: 1, MemoryMB: 99999, DiskMB: 100, Minutes: 5, Tier: "container"}, {CPUs: 1, MemoryMB: 1024, DiskMB: 100, Minutes: 99999, Tier: "container"}, {CPUs: 1, MemoryMB: 1024, DiskMB: 100, Minutes: 5, Tier: ""}} {
		if _, err := normalizeLimits(req, bad, info); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}

// Random edits must produce diffs that git applies cleanly and that give exactly the new content.
func TestDiffAgreesWithGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if runtime.GOOS == "windows" {
		// Windows t.TempDir() lives under %USERPROFILE%\AppData\Local\Temp, which checkWorkspaceChoice blocks.
		t.Setenv("USERPROFILE", t.TempDir())
	}
	r := rand.New(rand.NewSource(1))
	gen := func(n int) string {
		var s strings.Builder
		for i := range n {
			fmt.Fprintf(&s, "line %d\n", r.Intn(12)+i/9)
		}
		out := s.String()
		if r.Intn(3) == 0 {
			out = strings.TrimSuffix(out, "\n")
		}
		return out
	}
	for i := range 60 {
		src, work := t.TempDir(), t.TempDir()
		a := gen(r.Intn(40))
		lines := strings.SplitAfter(a, "\n")
		for range r.Intn(6) {
			if k := r.Intn(len(lines)); r.Intn(2) == 0 {
				lines = slices.Delete(lines, k, k+1)
				if len(lines) == 0 {
					lines = []string{""}
				}
			} else {
				lines = slices.Insert(lines, k, fmt.Sprintf("new %d\n", r.Intn(99)))
			}
		}
		files := map[string]string{"dir/f.txt": a, "gone.txt": gen(5) + "x"}
		for n, c := range files {
			os.MkdirAll(filepath.Dir(filepath.Join(src, n)), 0o755)
			os.WriteFile(filepath.Join(src, n), []byte(c), 0o644)
		}
		ws, err := copyIn(src, filepath.Join(work, "w"), filepath.Join(work, "b"), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		want := strings.Join(lines, "")
		os.WriteFile(filepath.Join(work, "w/dir/f.txt"), []byte(want), 0o644)
		os.WriteFile(filepath.Join(work, "w/added.txt"), []byte(gen(4)+"y"), 0o644)
		os.Remove(filepath.Join(work, "w/gone.txt"))
		p, err := ws.diffAgainst(filepath.Join(work, "w"))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("git", "-c", "core.autocrlf=false", "apply", "-")
		cmd.Dir, cmd.Stdin = src, strings.NewReader(p.Diff)
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(src))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("case %d: %s\n%s", i, out, p.Diff)
		}
		if b, _ := os.ReadFile(filepath.Join(src, "dir/f.txt")); string(b) != want {
			t.Fatalf("case %d: wrong content after git apply", i)
		}
		if _, err := os.Stat(filepath.Join(src, "gone.txt")); err == nil {
			t.Fatal("deletion missing")
		}
	}
}

func TestApplyAndBackup(t *testing.T) {
	if runtime.GOOS == "windows" {
		// Windows t.TempDir() lives under %USERPROFILE%\AppData\Local\Temp, which checkWorkspaceChoice blocks.
		t.Setenv("USERPROFILE", t.TempDir())
	}
	src, work, bak := t.TempDir(), t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(src, "a"), []byte("old\n"), 0o644)
	os.WriteFile(filepath.Join(src, "key.pem"), []byte("k"), 0o600)
	ws, err := copyIn(src, work+"/w", work+"/b", 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Skipped) != 1 {
		t.Fatal(ws.Skipped)
	}
	os.WriteFile(work+"/w/a", []byte("new\n"), 0o644)
	p, _ := ws.diffAgainst(work + "/w")
	if err := p.apply(bak); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(src + "/a"); string(b) != "new\n" {
		t.Fatal("not applied")
	}
	if err := p.apply(bak); err == nil {
		t.Fatal("applied twice over a changed file")
	}
}

func TestAuditChain(t *testing.T) {
	d := t.TempDir()
	a, _ := OpenAudit(d)
	a.Log("x", map[string]any{"n": 1.5, "s": []string{"a"}, "l": Limits{CPUs: 2}}, "one")
	b, _ := OpenAudit(d) // survives a restart
	b.Log("y", nil, "two")
	if n, err := VerifyAudit(a.path); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}

func TestLineWriterAndControl(t *testing.T) {
	var got []string
	w := &lineWriter{fn: func(s string) { got = append(got, s) }}
	w.Write([]byte("a\r\nCAPRI {\"prog"))
	w.Write([]byte("ress\":0.5}\nend"))
	w.Flush()
	if !slices.Equal(got, []string{"a", `CAPRI {"progress":0.5}`, "end"}) {
		t.Fatal(got)
	}
	if c, ok := parseControl(got[1]); !ok || *c.Progress != .5 {
		t.Fatal("control line")
	}
	if _, ok := parseControl("CAPRI {broken"); ok {
		t.Fatal("accepted broken control line")
	}
}

// ---- mock Pi: exercises the session code on every OS without a Raspberry Pi or containers ----

func newTestApp(t *testing.T) *App {
	a, err := NewApp(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.killSwitch)
	return a
}

type mockPi struct {
	t    *testing.T
	c    *Conn
	id   identity
	host string
}

func (m *mockPi) next(want string) Msg {
	m.t.Helper()
	for {
		f, err := readFrame(m.c.r, maxBlob)
		if err != nil {
			m.t.Fatalf("waiting for %s: %v", want, err)
		}
		if f.Type == want {
			return f
		}
		if f.Type == "error" {
			m.t.Fatalf("waiting for %s, got error %s", want, f.Body)
		}
	}
}

func TestMockPiFullSession(t *testing.T) {
	a := newTestApp(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go a.dial(l.Addr().String(), time.Second)
	raw, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	m := dialAsPi(t, raw)
	m.c.Send("hello", "", Hello{Name: "Mock"}, nil)
	m.next("hello.ok")
	m.next("pair.invite") // the host asks to connect by itself
	m.c.Send("grant.request", "", GrantRequest{Purpose: "x"}, nil)
	if f, _ := readFrame(m.c.r, 0); f.Type != "error" {
		t.Fatal("an unpaired device was not refused:", f.Type)
	}
	a.mu.Lock()
	s := a.sessions[m.id.fp]
	a.mu.Unlock()
	nP := bytes.Repeat([]byte{7}, 32)
	m.c.Send("pair.start", "", map[string]string{"commit": pairCommit(m.id.fp, m.host, nP)}, nil)
	var n struct{ Nonce string }
	json.Unmarshal(m.next("pair.nonce").Body, &n)
	nH, _ := hex.DecodeString(n.Nonce)
	m.c.Send("pair.reveal", "", map[string]string{"nonce": hex.EncodeToString(nP)}, nil)
	waitFor(t, func() bool { a.mu.Lock(); defer a.mu.Unlock(); return s.pair != nil && s.pair.Code != "" })
	if s.pair.Code != pairCode(m.id.fp, m.host, nP, nH) {
		t.Fatal("codes differ")
	}
	m.c.Send("pair.confirm", "", map[string]any{}, nil)
	time.Sleep(50 * time.Millisecond)
	if s.paired {
		t.Fatal("paired before the owner confirmed")
	}
	if err := s.confirmPair(); err != nil {
		t.Fatal(err)
	}
	m.next("pair.done")

	exe := "python3"
	if runtime.GOOS == "windows" {
		exe = "python"
	}
	if _, err := exec.LookPath(exe); err != nil {
		alt := "python"
		if exe == "python" {
			alt = "python3"
		}
		if _, err := exec.LookPath(alt); err != nil {
			t.Skip("no Python for the job part")
		}
		exe = alt
	}
	m.c.Send("grant.request", "", GrantRequest{Purpose: "hello job", Limits: Limits{CPUs: 1, MemoryMB: 512, DiskMB: 100, Minutes: 5, Images: []string{"x"}, Tier: "container"}}, nil)
	waitFor(t, func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.pending != nil })
	a.pending.answered <- Decision{Approve: true, Limits: Limits{CPUs: 1, MemoryMB: 512, DiskMB: 100, Minutes: 5, Tier: "process"}}
	var g GrantResult
	json.Unmarshal(m.next("grant.result").Body, &g)
	if g.Status != "approved" {
		t.Fatal(g)
	}
	run := func(id string, argv ...string) {
		m.c.Send("job.submit", "", JobSubmit{JobID: id, GrantID: g.GrantID, Image: "x", Argv: argv, Title: id}, nil)
	}
	run("hello", exe, "-c", "import os; print('CAPRI {\"progress\":0.5}'); open('ckpt/a','w').write('1'); print('CAPRI {\"checkpoint\":true}'); open('out/r','w').write('hi')")
	m.next("job.progress")
	if f := m.next("job.checkpoint"); len(f.Data) == 0 {
		t.Fatal("empty checkpoint")
	}
	var r JobResult
	f := m.next("job.result")
	json.Unmarshal(f.Body, &r)
	if r.Status != "ok" || sum(f.Data) != r.SHA256 || r.Isolation != "process" {
		t.Fatalf("%+v", r)
	}
	run("slow", exe, "-c", "import time; print('up', flush=True); time.sleep(60)")
	m.next("job.log")
	t0 := time.Now()
	a.killSwitch()
	if d := time.Since(t0); d > 5*time.Second {
		t.Fatalf("kill switch took %v", d)
	}
	waitFor(t, func() bool { a.mu.Lock(); defer a.mu.Unlock(); return a.jobs[len(a.jobs)-1].State == "stopped" })
}

func waitFor(t *testing.T, f func() bool) {
	t.Helper()
	for range 400 {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestModelNeedsPermission(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true; w.Write([]byte(`{"models":[{"name":"m"}]}`)) }))
	defer srv.Close()
	a := newTestApp(t)
	a.cfg.ModelURL = srv.URL
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()
	s := &Session{app: a, fp: "f", paired: true, conn: &Conn{w: c1}, done: make(chan struct{})}
	a.grants["g"] = &Grant{ID: "g", Device: "f", timer: time.NewTimer(time.Hour)}
	hit = false
	if err := s.handle(Msg{Type: "model.chat", Body: json.RawMessage(`{"grant_id":"g","model":"m"}`)}); err == nil || hit {
		t.Fatal("the model was used without permission")
	}
	delete(a.grants, "g")
}

// The owner is asked without pressing anything, the page is brought up once, and a no stays a no.
func TestAsksByItselfAndTakesNoForAnAnswer(t *testing.T) {
	old := askDelay
	askDelay = 10 * time.Millisecond
	defer func() { askDelay = old }()
	a := newTestApp(t)
	shown := make(chan struct{}, 8)
	a.attention = func() { shown <- struct{}{} }
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	cert, fp, err := loadIdentity(t.TempDir()) // one Capri, connecting twice
	if err != nil {
		t.Fatal(err)
	}
	connect := func() (*mockPi, chan error) {
		done := make(chan error, 1)
		go func() { done <- a.dial(l.Addr().String(), time.Second) }()
		raw, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		c := tls.Client(raw, &tls.Config{Certificates: []tls.Certificate{cert}, InsecureSkipVerify: true, NextProtos: []string{"capri/1"}, MinVersion: tls.VersionTLS13})
		if err := c.Handshake(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		m := &mockPi{t: t, id: identity{cert, fp}, host: fingerprint(c.ConnectionState().PeerCertificates[0].Raw), c: &Conn{r: bufio.NewReader(c), w: c}}
		m.c.Send("hello", "", Hello{Name: "Capri", Computer: "MY-PC"}, nil)
		var ok HelloOK
		json.Unmarshal(m.next("hello.ok").Body, &ok)
		if ok.Name != a.name {
			t.Fatal("Capri was not told this computer's name:", ok.Name)
		}
		return m, done
	}
	m, done := connect()
	m.next("pair.invite")
	nP := bytes.Repeat([]byte{7}, 32)
	m.c.Send("pair.start", "", map[string]string{"commit": pairCommit(fp, m.host, nP)}, nil)
	m.next("pair.nonce")
	m.c.Send("pair.reveal", "", map[string]string{"nonce": hex.EncodeToString(nP)}, nil)
	select {
	case <-shown:
	case <-time.After(3 * time.Second):
		t.Fatal("the owner was never shown the question")
	}
	a.mu.Lock()
	s := a.sessions[fp]
	state, _, _ := a.capriState()
	asking := state == "asking" && s.computer == "MY-PC" && !s.paired
	a.mu.Unlock()
	if !asking {
		t.Fatal("the page does not show a waiting question:", state)
	}
	s.cancelPair("you said no")
	m.next("pair.cancel")
	s.Close()
	<-done

	m2, done2 := connect() // the same Capri comes back
	m2.c.Send("ping", "", map[string]any{}, nil)
	f, err := readFrame(m2.c.r, 0)
	if err != nil || f.Type != "pong" {
		t.Fatal("asked again after a no:", f.Type, err)
	}
	a.mu.Lock()
	s2 := a.sessions[fp]
	a.mu.Unlock()
	if err := s2.invite(); err != nil { // the button still works
		t.Fatal(err)
	}
	m2.next("pair.invite")
	s2.Close()
	<-done2
}
