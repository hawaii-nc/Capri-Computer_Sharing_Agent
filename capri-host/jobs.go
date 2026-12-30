package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var envName = regexp.MustCompile(`^CAPRI_JOB_[A-Z0-9_]{1,40}$`)

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

// startJob validates a submission against its grant and runs it in the background.
func (a *App) startJob(s *Session, m JobSubmit, inputs []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	g := a.grants[m.GrantID]
	switch {
	case a.stopped:
		return errors.New("the owner has stopped Capri on this computer")
	case g == nil || g.Device != s.fp || time.Now().After(g.ExpiresAt):
		return errors.New("there is no active permission for this job")
	case g.busy:
		return errors.New("another job is still running under this permission")
	case len(m.JobID) == 0 || len(m.JobID) > 64 || len(m.Argv) == 0 || len(m.Argv) > 200:
		return errors.New("bad job description")
	case !slices.Contains(g.Limits.Images, m.Image):
		return fmt.Errorf("the image %q was not approved", m.Image)
	case m.GPU && !g.Limits.GPU:
		return errors.New("the GPU was not approved")
	case m.Workspace && g.ws == nil:
		return errors.New("no folder was approved")
	case int64(len(inputs)) > int64(g.Limits.DiskMB)<<20:
		return errors.New("the job files are larger than the approved disk space")
	}
	if err := a.checkFiles(s.fp, m.Files, int64(g.Limits.DiskMB)<<20); err != nil {
		return err
	}
	for k := range m.Env {
		if !envName.MatchString(k) {
			return fmt.Errorf("job settings must be named CAPRI_JOB_…, not %q", k)
		}
	}
	g.busy = true
	j := &JobView{ID: m.JobID, Title: clip(m.Title, 120), Kind: m.Kind, State: "starting", Tier: g.Limits.Tier, Started: time.Now(), grant: g, Log: []string{}}
	a.jobs = append(a.jobs, j)
	if len(a.jobs) > 50 {
		a.jobs = a.jobs[len(a.jobs)-50:]
	}
	go a.runJob(s, g, j, m, inputs)
	return nil
}

func (a *App) runJob(s *Session, g *Grant, j *JobView, m JobSubmit, inputs []byte) {
	res := JobResult{JobID: m.JobID, ExitCode: -1, Isolation: g.Limits.Tier}
	var out []byte
	var files int
	var returned int64
	t0 := time.Now()
	dir := filepath.Join(g.dir, "job-"+newID())
	fail := func(f string, x ...any) { res.Status, res.Reason = "failed", fmt.Sprintf(f, x...) }
	a.audit.Log("job.start", map[string]any{"argv": m.Argv, "image": m.Image, "gpu": m.GPU, "input_bytes": len(inputs), "resume_from_save": m.ResumeSeq}, "Started “%s” (%s).", j.Title, map[string]string{"container": "in a container", "process": "WITHOUT a container, weak isolation", "sandbox": "in the safety box"}[g.Limits.Tier])

	func() {
		for _, d := range []string{"in", "out", "ckpt"} {
			if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
				fail("%v", err)
				return
			}
		}
		if len(inputs) > 0 {
			if err := untar(inputs, dir, int64(g.Limits.DiskMB)<<20); err != nil {
				fail("job files: %v", err)
				return
			}
		}
		if err := a.placeFiles(s.fp, dir, m.Files); err != nil {
			fail("job files: %v", err)
			return
		}
		if m.Workspace { // lend the working copy to this job; it goes back afterwards
			os.RemoveAll(filepath.Join(dir, "repo"))
			if err := os.Rename(filepath.Join(g.dir, "repo"), filepath.Join(dir, "repo")); err != nil {
				fail("%v", err)
				return
			}
			defer os.Rename(filepath.Join(dir, "repo"), filepath.Join(g.dir, "repo"))
		}
		var seq int = m.ResumeSeq
		outDir := filepath.Join(dir, "out")
		ready := make(chan string, 4096)
		sent := map[string]bool{}
		sending := make(chan struct{})
		go func() {
			defer close(sending)
			for name := range ready {
				if n, err := s.sendFile(m.JobID, outDir, name); err == nil {
					sent[name] = true
					returned += n
				}
			}
		}()
		closeReady := sync.OnceFunc(func() { close(ready); <-sending })
		defer closeReady()
		var logBytes atomic.Int64
		lastUI := time.Time{}
		onLine := func(stream string) func(string) {
			return func(line string) {
				if c, ok := parseControl(line); ok && stream == "out" {
					a.mu.Lock()
					if c.Progress != nil {
						p := min(1, max(0, *c.Progress))
						j.Progress = &p
					}
					if c.Message != "" {
						j.Message = clip(c.Message, 200)
					}
					if c.Metrics != nil {
						j.Metrics = c.Metrics
					}
					a.mu.Unlock()
					if name, ok := strings.CutPrefix(c.File, "out/"); ok && m.Stream {
						select {
						case ready <- name:
						default: // sent with the rest at the end
						}
					}
					s.conn.Send("job.progress", "", map[string]any{"job_id": m.JobID, "progress": c.Progress, "message": c.Message, "metrics": c.Metrics}, nil)
					if c.Checkpoint {
						b, n, err := tarDir(filepath.Join(dir, "ckpt"), maxBlob/2)
						if err == nil && n > 0 {
							seq++
							if s.conn.Send("job.checkpoint", "", map[string]any{"job_id": m.JobID, "seq": seq, "sha256": sum(b), "progress": c.Progress}, b) == nil {
								a.mu.Lock()
								j.Saves++
								a.mu.Unlock()
							}
						}
					}
				} else if logBytes.Add(int64(len(line)+1)) < 8<<20 {
					line = strings.ToValidUTF8(line, "?")
					a.mu.Lock()
					j.Log = append(j.Log, clip(line, 500))
					if len(j.Log) > 200 {
						j.Log = j.Log[len(j.Log)-200:]
					}
					a.mu.Unlock()
					s.conn.Send("job.log", "", map[string]any{"job_id": m.JobID, "stream": stream, "text": line}, nil)
				}
				if time.Since(lastUI) > 200*time.Millisecond {
					lastUI = time.Now()
					a.changed()
				}
			}
		}
		stdout, stderr := &lineWriter{fn: onLine("out")}, &lineWriter{fn: onLine("err")}
		left := time.Until(g.ExpiresAt)
		if m.TimeoutS > 0 {
			left = min(left, time.Duration(m.TimeoutS)*time.Second)
		}
		spec := RunSpec{Name: "capri-" + newID()[:12], Image: m.Image, Argv: m.Argv, Env: m.Env, Dir: dir, Lim: g.Limits, GPU: m.GPU, Stdout: stdout, Stderr: stderr, Timeout: left,
			OnNet: func(host string, ok bool) {
				a.audit.Log("network", map[string]any{"host": host, "allowed": ok}, "“%s” tried to reach %s: %s.", j.Title, host, map[bool]string{true: "allowed", false: "blocked"}[ok])
			}}
		a.mu.Lock()
		stop := j.stopWhy != ""
		a.mu.Unlock()
		if stop {
			return
		}
		var proc Proc
		var err error
		if !m.GPU && spec.Env["CAPRI_JOB_GPU"] != "" { // the job's own setting must not outrank the owner's answer
			spec.Env["CAPRI_JOB_GPU"] = "0"
		}
		switch g.Limits.Tier {
		case "container":
			proc, err = startContainer(a.engine, spec)
		case "sandbox":
			exe := ""
			switch kit := boxKit(Limits{Images: []string{m.Image}}); { // the job's own image, which its grant had to include
			case kit == "blender" && spec.Argv[0] == "blender":
				exe = a.blenderPath()
			case kit == "python" && isPython(spec.Argv[0]):
				exe = a.kitPython(m.GPU)
				spec.Env = maps.Clone(spec.Env)
				if spec.Env == nil {
					spec.Env = map[string]string{}
				}
				spec.Env["OMP_NUM_THREADS"] = strconv.Itoa(max(1, int(g.Limits.CPUs))) // PyTorch would take every core
				if !m.GPU {
					spec.Env["CUDA_VISIBLE_DEVICES"] = "-1"
				}
			}
			if exe == "" {
				fail("the safety box only runs Blender renders and Python programs")
				return
			}
			spec.Argv = append([]string{exe}, spec.Argv[1:]...)
			if err = os.MkdirAll(filepath.Join(dir, "tmp"), 0o700); err == nil {
				proc, err = startBox(spec, scrubbedEnv(dir, spec.Env))
			}
		default:
			proc, err = startProcess(spec)
		}
		if err != nil {
			fail("%v", err)
			return
		}
		res.SetupS = time.Since(t0).Seconds()
		a.mu.Lock()
		j.proc, j.State = proc, "running"
		stop = j.stopWhy != ""
		a.mu.Unlock()
		a.changed()
		if stop {
			proc.Kill()
		}
		done, diskFull := make(chan struct{}), atomic.Bool{}
		go func() {
			for {
				select {
				case <-done:
					return
				case <-time.After(2 * time.Second):
					if dirSize(dir) > int64(g.Limits.DiskMB)<<20 {
						diskFull.Store(true)
						proc.Kill()
						return
					}
				}
			}
		}()
		code, reason, err := proc.Wait()
		close(done)
		stdout.Flush()
		stderr.Flush()
		res.ExitCode, res.Reason = code, reason
		switch {
		case err != nil:
			fail("%v", err)
		case diskFull.Load():
			fail("disk limit reached")
		case code == 0 && reason == "":
			res.Status = "ok"
		default:
			res.Status = "failed"
			if reason == "" {
				res.Reason = fmt.Sprintf("the program ended with code %d", code)
			}
		}
		if diskFull.Load() {
			return
		}
		if m.Stream {
			closeReady()
			for _, name := range outputNames(outDir) {
				if !sent[name] {
					n, err := s.sendFile(m.JobID, outDir, name)
					if err != nil {
						fail("results could not be sent: %v", err)
						return
					}
					sent[name] = true
					returned += n
				}
			}
			files = len(sent)
			return
		}
		if out, files, err = tarDir(filepath.Join(dir, "out"), min(maxBlob/2, int64(g.Limits.DiskMB)<<20)); errors.Is(err, errTooBig) {
			out = nil
			fail("the results are larger than the %d MB of disk you allowed (or the 128 MB transfer limit)", g.Limits.DiskMB)
		} else if err != nil {
			out = nil
			fail("results could not be collected: %v", err)
		}
	}()

	a.mu.Lock()
	if j.stopWhy != "" {
		res.Status, res.Reason, out, files = "stopped", j.stopWhy, nil, 0
	}
	now := time.Now()
	j.State, j.Reason, j.Ended, j.proc = res.Status, res.Reason, &now, nil
	g.busy = false
	gone := a.grants[g.ID] == nil
	a.flash, a.flashEnd = map[bool]string{true: "success", false: "error"}[res.Status == "ok"], now.Add(6*time.Second)
	a.mu.Unlock()
	time.AfterFunc(6200*time.Millisecond, a.changed)
	os.RemoveAll(dir)
	if gone {
		os.RemoveAll(g.dir)
	}
	res.WallS = time.Since(t0).Seconds()
	if len(out) > 0 {
		res.SHA256 = sum(out)
	}
	why := ""
	if res.Reason != "" {
		why = " (" + res.Reason + ")"
	}
	a.audit.Log("job.end", map[string]any{"status": res.Status, "exit_code": res.ExitCode, "seconds": res.WallS, "returned_files": files, "returned_bytes": returned + int64(len(out))}, "“%s” %s%s after %.0f seconds. %d result files went back to Capri.", j.Title, map[string]string{"ok": "finished", "failed": "failed", "stopped": "was stopped"}[res.Status], why, res.WallS, files)
	s.conn.Send("job.result", "", res, out)
}

// collectPatch compares the working copy with the pristine one and queues the diff for the owner.
func (a *App) collectPatch(s *Session, grantID, jobID string) (*Patch, error) {
	a.mu.Lock()
	g := a.grants[grantID]
	if g == nil || g.Device != s.fp || g.ws == nil {
		a.mu.Unlock()
		return nil, errors.New("no folder was approved")
	}
	if g.busy {
		a.mu.Unlock()
		return nil, errors.New("a job is still using the folder")
	}
	g.busy = true
	a.mu.Unlock()
	p, err := g.ws.diffAgainst(filepath.Join(g.dir, "repo"))
	a.mu.Lock()
	g.busy = false
	gone := a.grants[g.ID] == nil
	if err == nil && len(p.Changes) > 0 {
		p.JobID = jobID
		a.patches = append(a.patches, p)
		if len(a.patches) > 20 {
			a.patches = a.patches[1:]
		}
	}
	a.mu.Unlock()
	if gone {
		os.RemoveAll(g.dir)
	}
	if err != nil {
		return nil, err
	}
	a.audit.Log("patch.ready", map[string]any{"files": p.Changes}, "Capri proposes changes to %d files in %s. Your files are unchanged until you approve.", len(p.Changes), p.Folder)
	return p, nil
}
