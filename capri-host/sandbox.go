package main

// Where jobs run. Two tiers:
//   container  Docker or Podman: no network, read-only root, no capabilities, only the job folder mounted.
//   process    a plain child process with a scrubbed environment. NOT a security boundary: it runs as the
//              owner's user and can read whatever that user can. Used only if the owner explicitly accepts it.

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	imageBase    = "python:3.12-slim"
	imageML      = "capri/ml:1"
	imageBlender = "capri/blender:1"
)

//go:embed assets/ml.Dockerfile
var mlDockerfile []byte

//go:embed assets/blender.Dockerfile
var blenderDockerfile []byte

//go:embed assets/netproxy.py
var netproxyPy string

type RunSpec struct {
	Name    string
	Image   string
	Argv    []string
	Env     map[string]string
	Dir     string // host folder that becomes /work
	Lim     Limits
	GPU     bool
	OnNet   func(host string, allowed bool)
	Stdout  io.Writer
	Stderr  io.Writer
	Timeout time.Duration
}

type Proc interface {
	Wait() (exit int, reason string, err error)
	Kill()
	Pause() error
	Resume() error
}

func cliOutput(d time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	hideWindow(cmd)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.Output()
	if err != nil {
		if s := strings.TrimSpace(errb.String()); s != "" {
			err = errors.New(lastLine(s))
		}
	}
	return strings.TrimSpace(string(out)), err
}
func lastLine(s string) string { l := strings.Split(strings.TrimSpace(s), "\n"); return l[len(l)-1] }

// detectRuntimes lists what this computer can use, strongest first.
func detectRuntimes() (list []Runtime, engine string) {
	for _, name := range []string{"docker", "podman"} {
		if _, err := exec.LookPath(name); err != nil {
			continue
		}
		q := "{{.OSType}}"
		if name == "podman" {
			q = "{{.Host.OS}}"
		}
		osType, err := cliOutput(8*time.Second, name, "info", "--format", q)
		switch {
		case err != nil:
			list = append(list, Runtime{Name: name, Tier: "container", Note: "installed but not running"})
		case osType != "linux":
			list = append(list, Runtime{Name: name, Tier: "container", Note: "switch it to Linux containers"})
		default:
			list = append(list, Runtime{Name: name, Tier: "container", Ready: true})
			if engine == "" {
				engine = name
			}
		}
	}
	list = append(list, Runtime{Name: "restricted process", Tier: "process", Ready: true, Note: "weak isolation: can read your files"})
	return
}

func imagePresent(engine, image string) bool {
	_, err := cliOutput(10*time.Second, engine, "image", "inspect", "--format", "{{.Id}}", image)
	return err == nil
}

// fetchImage downloads or builds an image. Callers must have the owner's explicit yes.
func fetchImage(engine, image string, gpu bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, engine, "pull", image)
	if image == imageML {
		index := "https://download.pytorch.org/whl/cpu" // much smaller, for computers without a usable GPU
		if gpu {
			index = "https://pypi.org/simple"
		}
		cmd = exec.CommandContext(ctx, engine, "build", "-t", imageML, "--build-arg", "TORCH_INDEX="+index, "-")
		cmd.Stdin = bytes.NewReader(mlDockerfile)
	}
	if image == imageBlender {
		cmd = exec.CommandContext(ctx, engine, "build", "-t", imageBlender, "-")
		cmd.Stdin = bytes.NewReader(blenderDockerfile)
	}
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", image, lastLine(string(out)))
	}
	return nil
}

func validImage(s string) bool {
	if s == "" || len(s) > 200 || strings.HasPrefix(s, "-") {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/:@", r)) {
			return false
		}
	}
	return true
}

// containerArgs is separate from startContainer so tests can check every flag.
func containerArgs(engine string, s RunSpec, network string) []string {
	mem := strconv.Itoa(s.Lim.MemoryMB) + "m"
	a := []string{"run", "--name", s.Name, "--label", "capri=job", "--pull", "never", "--init",
		"--network", network, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--ipc", "private", "--pids-limit", "512", "--ulimit", "core=0", "--hostname", "capri-job",
		"--cpus", strconv.FormatFloat(s.Lim.CPUs, 'f', 2, 64), "--memory", mem, "--memory-swap", mem, "--shm-size", "256m",
		"--tmpfs", "/tmp:rw,nosuid,nodev,size=512m", "--mount", "type=bind,source=" + s.Dir + ",target=/work", "--workdir", "/work",
		"--env", "HOME=/tmp", "--env", "CAPRI_WORK=/work", "--env", "PYTHONUNBUFFERED=1", "--env", "PYTHONDONTWRITEBYTECODE=1",
		"--env", "OMP_NUM_THREADS=" + strconv.Itoa(max(1, int(s.Lim.CPUs)))}
	switch {
	case runtime.GOOS != "linux":
		a = append(a, "--user", "1000:1000")
	case os.Getuid() == 0:
		a = append(a, "--user", "65534:65534")
	default:
		a = append(a, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
		if engine == "podman" {
			a = append(a, "--userns", "keep-id")
		}
	}
	if network != "none" {
		a = append(a, "--dns", "127.0.0.1") // names are resolved by the proxy only, so DNS can't carry data out
	}
	if s.GPU {
		if engine == "podman" {
			a = append(a, "--device", "nvidia.com/gpu=all")
		} else {
			a = append(a, "--gpus", "all")
		}
	}
	for k, v := range s.Env {
		a = append(a, "--env", k+"="+v)
	}
	return append(append(a, s.Image), s.Argv...)
}

type containerProc struct {
	engine, name string
	cmd          *exec.Cmd
	net          *netGuard
	mu           sync.Mutex
	timedOut     bool
	timer        *time.Timer
}

func startContainer(engine string, s RunSpec) (Proc, error) {
	p := &containerProc{engine: engine, name: s.Name}
	network := "none"
	if len(s.Lim.Network) > 0 {
		g, err := startNetGuard(engine, s.Name, s.Lim.Network, s.OnNet)
		if err != nil {
			return nil, fmt.Errorf("the network allowlist could not be set up, so the job was not started: %w", err)
		}
		p.net, network = g, g.network
		env := map[string]string{"HTTP_PROXY": g.url, "HTTPS_PROXY": g.url, "http_proxy": g.url, "https_proxy": g.url}
		for k, v := range s.Env {
			env[k] = v
		}
		s.Env = env
	}
	if os.Getuid() == 0 && runtime.GOOS == "linux" {
		filepath.WalkDir(s.Dir, func(f string, d os.DirEntry, err error) error { os.Lchown(f, 65534, 65534); return nil })
	}
	p.cmd = exec.Command(engine, containerArgs(engine, s, network)...)
	hideWindow(p.cmd)
	p.cmd.Stdout, p.cmd.Stderr = s.Stdout, s.Stderr
	if err := p.cmd.Start(); err != nil {
		p.cleanup()
		return nil, err
	}
	p.timer = time.AfterFunc(s.Timeout, func() { p.mu.Lock(); p.timedOut = true; p.mu.Unlock(); p.Kill() })
	return p, nil
}
func (p *containerProc) cleanup() {
	cliOutput(20*time.Second, p.engine, "rm", "-f", p.name)
	if p.net != nil {
		p.net.stop()
	}
}
func (p *containerProc) Wait() (int, string, error) {
	err := p.cmd.Wait()
	p.timer.Stop()
	oom, _ := cliOutput(10*time.Second, p.engine, "inspect", "--format", "{{.State.OOMKilled}}", p.name)
	p.cleanup()
	p.mu.Lock()
	defer p.mu.Unlock()
	code := p.cmd.ProcessState.ExitCode()
	switch {
	case p.timedOut:
		return code, "time limit reached", nil
	case oom == "true":
		return code, "memory limit reached", nil
	}
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return code, "", err
	}
	return code, "", nil
}
func (p *containerProc) Kill() {
	// The container may not exist yet if Kill comes right after Start, so retry briefly.
	for i := 0; i < 20; i++ {
		if _, err := cliOutput(15*time.Second, p.engine, "kill", p.name); err == nil {
			return
		}
		if st, err := cliOutput(5*time.Second, p.engine, "inspect", "--format", "{{.State.Status}}", p.name); err == nil && (st == "exited" || st == "dead") {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	p.cmd.Process.Kill()
}
func (p *containerProc) Pause() error {
	_, err := cliOutput(15*time.Second, p.engine, "pause", p.name)
	return err
}
func (p *containerProc) Resume() error {
	_, err := cliOutput(15*time.Second, p.engine, "unpause", p.name)
	return err
}

// ---- network allowlist ----
//
// The job joins a private network with no route out and no address for the host.
// Its only neighbour is a small proxy container that forwards to the approved names
// and reports every attempt, which goes to the audit log.

type netGuard struct {
	engine, network, outer, proxy, url string
	cmd                                *exec.Cmd
}

func startNetGuard(engine, name string, allow []string, on func(string, bool)) (*netGuard, error) {
	g := &netGuard{engine: engine, network: name + "-net", outer: name + "-out", proxy: name + "-proxy"}
	if engine != "docker" {
		return nil, errors.New("this option currently needs Docker")
	}
	if _, err := cliOutput(20*time.Second, engine, "network", "create", "--internal", "--label", "capri=job", "-o", "com.docker.network.bridge.gateway_mode_ipv4=isolated", g.network); err != nil {
		return nil, err
	}
	fail := func(err error) (*netGuard, error) { g.stop(); return nil, err }
	if _, err := cliOutput(20*time.Second, engine, "network", "create", "--label", "capri=job", g.outer); err != nil {
		return fail(err)
	}
	if _, err := cliOutput(30*time.Second, engine, "create", "--name", g.proxy, "--label", "capri=job", "--pull", "never", "--network", g.outer, "--read-only", "--cap-drop", "ALL",
		"--security-opt", "no-new-privileges", "--user", "65534:65534", "--memory", "128m", "--pids-limit", "128", "--init", "--env", "CAPRI_ALLOW="+strings.Join(allow, ","), imageBase, "python3", "-u", "-c", netproxyPy); err != nil {
		return fail(err)
	}
	if _, err := cliOutput(20*time.Second, engine, "network", "connect", "--alias", "capri-proxy", g.network, g.proxy); err != nil {
		return fail(err)
	}
	g.cmd = exec.Command(engine, "start", "-a", g.proxy)
	hideWindow(g.cmd)
	out, err := g.cmd.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	if err := g.cmd.Start(); err != nil {
		return fail(err)
	}
	ready := make(chan bool, 1)
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			w := strings.Fields(sc.Text())
			if len(w) == 1 && w[0] == "READY" {
				ready <- true
			} else if len(w) == 2 && on != nil {
				on(w[1], w[0] == "ALLOW")
			}
		}
		close(ready)
	}()
	select {
	case ok := <-ready:
		if !ok {
			return fail(errors.New("the proxy did not start"))
		}
	case <-time.After(20 * time.Second):
		return fail(errors.New("the proxy did not start in time"))
	}
	ip, err := cliOutput(10*time.Second, engine, "inspect", "--format", `{{(index .NetworkSettings.Networks "`+g.network+`").IPAddress}}`, g.proxy)
	if err != nil || ip == "" {
		return fail(errors.New("the proxy has no address"))
	}
	g.url = "http://" + ip + ":3128"
	return g, nil
}
func (g *netGuard) stop() {
	cliOutput(20*time.Second, g.engine, "rm", "-f", g.proxy)
	cliOutput(20*time.Second, g.engine, "network", "rm", g.network)
	cliOutput(20*time.Second, g.engine, "network", "rm", g.outer)
}

// sweep removes containers and networks left by a crash of an earlier run.
func sweep(engine string) {
	if engine == "" {
		return
	}
	if ids, err := cliOutput(15*time.Second, engine, "ps", "-aq", "--filter", "label=capri=job"); err == nil && ids != "" {
		cliOutput(30*time.Second, engine, append([]string{"rm", "-f"}, strings.Fields(ids)...)...)
	}
	if ids, err := cliOutput(15*time.Second, engine, "network", "ls", "-q", "--filter", "label=capri=job"); err == nil && ids != "" {
		cliOutput(30*time.Second, engine, append([]string{"network", "rm"}, strings.Fields(ids)...)...)
	}
}

// ---- fallback: restricted child process ----

type processProc struct {
	cmd      *exec.Cmd
	mu       sync.Mutex
	timedOut bool
	timer    *time.Timer
	release  func()
}

// scrubbedEnv passes nothing from the owner's environment except what an OS needs to start a program.
func scrubbedEnv(dir string, extra map[string]string) []string {
	env := []string{"HOME=" + dir, "USERPROFILE=" + dir, "TMPDIR=" + filepath.Join(dir, "tmp"), "TEMP=" + filepath.Join(dir, "tmp"), "TMP=" + filepath.Join(dir, "tmp"),
		"CAPRI_WORK=" + dir, "PYTHONUNBUFFERED=1", "PYTHONDONTWRITEBYTECODE=1", "PYTHONNOUSERSITE=1", "LANG=C.UTF-8"}
	keep := []string{"PATH"}
	if runtime.GOOS == "windows" {
		keep = append(keep, "SystemRoot", "windir", "ComSpec", "PATHEXT", "NUMBER_OF_PROCESSORS")
	}
	for _, k := range keep {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	return env
}

// findBlender looks where Blender installs itself, since it does not put itself on PATH.
func findBlender() string {
	found, _ := filepath.Glob(filepath.Join(os.Getenv("ProgramFiles"), "Blender Foundation", "Blender *", "blender.exe"))
	if runtime.GOOS == "darwin" {
		found, _ = filepath.Glob("/Applications/Blender*.app/Contents/MacOS/Blender")
	}
	if len(found) == 0 {
		return ""
	}
	slices.Sort(found)
	return found[len(found)-1]
}

func startProcess(s RunSpec) (Proc, error) {
	argv := slices.Clone(s.Argv)
	exe, err := exec.LookPath(argv[0])
	// On Windows, python3 often resolves to the Microsoft Store alias stub under WindowsApps.
	if (err != nil || (runtime.GOOS == "windows" && strings.Contains(strings.ToLower(exe), `\windowsapps\`))) && argv[0] == "python3" {
		if p, e := exec.LookPath("python"); e == nil {
			exe, err = p, nil
		}
	}
	if err != nil && argv[0] == "blender" {
		if p := findBlender(); p != "" {
			exe, err = p, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s is not installed on this computer", argv[0])
	}
	os.MkdirAll(filepath.Join(s.Dir, "tmp"), 0o700)
	p := &processProc{cmd: exec.Command(exe, argv[1:]...)}
	p.cmd.Dir, p.cmd.Env, p.cmd.Stdout, p.cmd.Stderr = s.Dir, scrubbedEnv(s.Dir, s.Env), s.Stdout, s.Stderr
	p.cmd.WaitDelay = 3 * time.Second
	if p.release, err = startConfined(p.cmd, s.Lim); err != nil {
		return nil, err
	}
	p.timer = time.AfterFunc(s.Timeout, func() { p.mu.Lock(); p.timedOut = true; p.mu.Unlock(); p.Kill() })
	return p, nil
}
func (p *processProc) Wait() (int, string, error) {
	err := p.cmd.Wait()
	p.timer.Stop()
	killTree(p.cmd) // stray children
	p.release()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timedOut {
		return p.cmd.ProcessState.ExitCode(), "time limit reached", nil
	}
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) && !errors.Is(err, exec.ErrWaitDelay) {
		return -1, "", err
	}
	return p.cmd.ProcessState.ExitCode(), "", nil
}
func (p *processProc) Kill()         { killTree(p.cmd) }
func (p *processProc) Pause() error  { return pauseTree(p.cmd, true) }
func (p *processProc) Resume() error { return pauseTree(p.cmd, false) }

// ---- output parsing ----

// jobControl is a line the job prints as: CAPRI {"progress":0.4,"message":"epoch 4","metrics":{...},"checkpoint":true}
type jobControl struct {
	File       string             `json:"file"` // a finished result, for example out/frame_0001.png
	Progress   *float64           `json:"progress,omitempty"`
	Message    string             `json:"message,omitempty"`
	Metrics    map[string]float64 `json:"metrics,omitempty"`
	Checkpoint bool               `json:"checkpoint,omitempty"`
}

type lineWriter struct {
	buf bytes.Buffer
	fn  func(string)
	mu  sync.Mutex
}

func (l *lineWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Write(b)
	for {
		i := bytes.IndexByte(l.buf.Bytes(), '\n')
		if i < 0 {
			if l.buf.Len() > 64<<10 {
				l.fn(string(l.buf.Next(64 << 10)))
				continue
			}
			return len(b), nil
		}
		l.fn(strings.TrimRight(string(l.buf.Next(i+1)), "\r\n"))
	}
}
func (l *lineWriter) Flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buf.Len() > 0 {
		l.fn(l.buf.String())
		l.buf.Reset()
	}
}
func parseControl(line string) (jobControl, bool) {
	var c jobControl
	rest, ok := strings.CutPrefix(line, "CAPRI {")
	if !ok {
		return c, false
	}
	return c, json.Unmarshal([]byte("{"+rest), &c) == nil
}
