package main

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const Version = "0.9.0"

// Grant is one approved, limited, expiring permission.
type Grant struct {
	ID        string    `json:"id"`
	Device    string    `json:"device"` // fingerprint
	Purpose   string    `json:"purpose"`
	Limits    Limits    `json:"limits"`
	ExpiresAt time.Time `json:"expires_at"`
	Reconnect bool      `json:"reconnect"`
	Folder    string    `json:"folder,omitempty"`
	Skipped   int       `json:"skipped"`
	ByRules   bool      `json:"by_rules,omitempty"`
	dir       string    // scratch folder on this computer, deleted when the grant ends
	ws        *Workspace
	timer     *time.Timer
	busy      bool
}

type Pending struct {
	ID       string       `json:"id"`
	Device   string       `json:"device"`
	Name     string       `json:"name"`
	Req      GrantRequest `json:"req"`
	Missing  []string     `json:"missing"`             // images that would have to be downloaded
	Box      bool         `json:"box"`                 // this can run in the safety box, without a container
	Pack     bool         `json:"pack"`                // the box would need that kit downloaded first
	Kit      string       `json:"kit"`                 // what the box would use: "blender" or "python"
	Card     string       `json:"card,omitempty"`      // the NVIDIA card this could train on
	PackCard bool         `json:"pack_card,omitempty"` // using it needs the larger kit downloaded first
	KitMB    [2]int       `json:"kit_mb"`              // download sizes: for the processor, for the card
	Working  string       `json:"working,omitempty"`
	Error    string       `json:"error,omitempty"`
	answered chan Decision
	refused  bool // the owner said no, possibly while an earlier yes was still being carried out
	sess     *Session
}

// Decision is what the owner chose on the consent screen.
type Decision struct {
	ID        string `json:"id"`
	Approve   bool   `json:"approve"`
	Limits    Limits `json:"limits"`
	Folder    string `json:"folder"`
	Reconnect bool   `json:"reconnect"`
	Download  bool   `json:"download"`
	byRules   bool
}

type JobView struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Kind     string             `json:"kind"`
	State    string             `json:"state"` // starting | running | paused | ok | failed | stopped
	Reason   string             `json:"reason,omitempty"`
	Progress *float64           `json:"progress,omitempty"`
	Message  string             `json:"message,omitempty"`
	Metrics  map[string]float64 `json:"metrics,omitempty"`
	Tier     string             `json:"tier"`
	Started  time.Time          `json:"started"`
	Ended    *time.Time         `json:"ended,omitempty"`
	Log      []string           `json:"log"`
	Saves    int                `json:"saves"`
	grant    *Grant
	proc     Proc
	stopWhy  string
}

func (j *JobView) active() bool {
	return j.State == "starting" || j.State == "running" || j.State == "paused"
}

type App struct {
	mu       sync.Mutex
	dir      string
	cfg      *Config
	audit    *Audit
	id       *identity
	info     HostInfo
	engine   string
	sessions map[string]*Session // by fingerprint
	pending  *Pending
	offers   map[string]string // Capris that could be reached from other networks, and where
	tail     *Tailnet
	awayMu   sync.Mutex // one change of the above at a time
	starting bool       // rules are starting something right now
	grants   map[string]*Grant
	jobs     []*JobView
	patches  []*Patch
	stopped  bool // kill switch engaged
	subs     map[chan struct{}]bool
	flash    string // short-lived character state after a job
	flashEnd time.Time
	scratch  string

	name      string          // what Capri is told this computer is called
	declined  map[string]bool // Capris the owner turned away, ignored or removed
	asked     map[string]bool // Capris the page has already been brought up for
	lastAsk   time.Time
	started   time.Time
	attention func() // brings up the consent page; nil when the owner asked for it never to open by itself
}

func NewApp(dir string) (*App, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	cert, fp, err := loadIdentity(dir)
	if err != nil {
		return nil, fmt.Errorf("device identity: %w", err)
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, fmt.Errorf("config.json: %w", err)
	}
	au, err := OpenAudit(dir)
	if err != nil {
		return nil, err
	}
	a := &App{dir: dir, cfg: cfg, audit: au, id: &identity{cert, fp}, sessions: map[string]*Session{}, grants: map[string]*Grant{}, subs: map[chan struct{}]bool{}, offers: map[string]string{}, scratch: filepath.Join(dir, "scratch"),
		declined: map[string]bool{}, asked: map[string]bool{}, started: time.Now()}
	if a.name, _ = os.Hostname(); a.name == "" {
		a.name = "host-" + fp[:6]
	}
	a.name = clip(a.name, 40)
	os.RemoveAll(a.scratch) // leftovers from a crash
	if err := os.MkdirAll(a.scratch, 0o700); err != nil {
		return nil, err
	}
	au.hook = a.changed
	a.info, a.engine = hostInfo()
	a.fillTools(&a.info)
	a.info.Model = modelReachable(cfg.ModelURL)
	sweep(a.engine)
	go func() {
		for now := range time.Tick(10 * time.Second) {
			a.enforceRules(now)
		}
	}()
	au.Log("app.start", nil, "Capri host started. Nothing is allowed until you approve it.")
	return a, nil
}

var askDelay = 2 * time.Second // long enough for a page that is just opening to count as open

// askOwner brings the consent page up when a connection request is waiting: once for each Capri, at most once a
// minute, and not on top of the page the app has only just opened.
func (a *App) askOwner(s *Session) {
	time.AfterFunc(askDelay, func() {
		a.mu.Lock()
		justOpened := len(a.subs) > 0 && time.Since(a.started) < 15*time.Second
		show := a.attention != nil && s.pair != nil && !s.pair.mine && !a.asked[s.fp] && !justOpened && time.Since(a.lastAsk) > time.Minute
		if show {
			a.asked[s.fp], a.lastAsk = true, time.Now()
		}
		a.mu.Unlock()
		if show {
			a.attention()
		}
	})
}

func (a *App) changed() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for c := range a.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// ---- grants ----

func normalizeLimits(req, got Limits, info HostInfo) (Limits, error) {
	l := got
	// The owner can lower or raise numbers, but can never hand out more kinds of access than were asked for.
	l.GPU = got.GPU && req.GPU && len(info.GPUs) > 0
	l.Model = got.Model && req.Model
	l.Workspace = got.Workspace && req.Workspace
	l.Images = slices.Clone(req.Images)
	l.Network = nil
	for _, h := range got.Network {
		if slices.Contains(req.Network, h) {
			l.Network = append(l.Network, h)
		}
	}
	if l.Tier != "container" && l.Tier != "process" && l.Tier != "sandbox" {
		return l, errors.New("choose an isolation level")
	}
	if math.IsNaN(l.CPUs) || l.CPUs < 0.25 || l.CPUs > float64(info.CPUs) {
		return l, fmt.Errorf("CPU must be between 0.25 and %d cores", info.CPUs)
	}
	if l.MemoryMB < 256 || l.MemoryMB > info.MemoryMB {
		return l, fmt.Errorf("memory must be between 256 and %d MB", info.MemoryMB)
	}
	if l.DiskMB < 50 || l.DiskMB > 500_000 {
		return l, errors.New("disk must be between 50 MB and 500 GB")
	}
	if l.Minutes < 1 || l.Minutes > 24*60 {
		return l, errors.New("time must be between 1 minute and 24 hours")
	}
	return l, nil
}

func validHostName(h string) bool {
	if len(h) == 0 || len(h) > 253 || !strings.Contains(h, ".") {
		return false
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

func (a *App) checkRequest(r *GrantRequest) error {
	if len(r.Purpose) == 0 || len(r.Purpose) > 500 || len(r.Tasks) > 20 {
		return errors.New("the request needs a short purpose")
	}
	for _, i := range r.Limits.Images {
		if !validImage(i) {
			return fmt.Errorf("bad image name %q", i)
		}
	}
	if len(r.Limits.Images) == 0 || len(r.Limits.Images) > 5 || len(r.Limits.Network) > 20 {
		return errors.New("the request needs 1 to 5 images and at most 20 network names")
	}
	for i, h := range r.Limits.Network {
		h = strings.ToLower(h)
		if !validHostName(h) {
			return fmt.Errorf("bad network name %q", h)
		}
		r.Limits.Network[i] = h
	}
	return nil
}

// missingImages is what a container would still have to download. Without a container program it is empty.
func missingImages(engine string, r GrantRequest) (missing []string) {
	if engine == "" {
		return nil
	}
	need := r.Limits.Images
	if len(r.Limits.Network) > 0 && !slices.Contains(need, imageBase) {
		need = append(slices.Clone(need), imageBase)
	}
	for _, i := range need {
		if !imagePresent(engine, i) {
			missing = append(missing, i)
		}
	}
	return missing
}

// handleGrantRequest blocks until the owner answers, the device disconnects, or 10 minutes pass.
func (a *App) handleGrantRequest(s *Session, r GrantRequest) GrantResult {
	deny := func(why string) GrantResult { return GrantResult{Status: "denied", Reason: why} }
	if err := a.checkRequest(&r); err != nil {
		return deny(err.Error())
	}
	p := &Pending{ID: newID(), Device: s.fp, Name: s.name, Req: r, answered: make(chan Decision, 1), sess: s}
	p.Missing = missingImages(a.engine, r)
	if p.Kit = boxKit(r.Limits); p.Kit != "" {
		p.Box, p.Pack = true, p.Kit == "blender" && a.blenderPath() == "" || p.Kit == "python" && a.kitPython(false) == ""
		a.mu.Lock()
		g := trainCard(a.info.GPUs)
		a.mu.Unlock()
		if p.Kit == "python" {
			p.KitMB = [2]int{kitMB(false), kitMB(true)}
			if g != nil && r.Limits.GPU {
				p.Card, p.PackCard = g.Name, a.kitPython(true) == ""
			}
		}
	}
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		return deny("the owner has stopped Capri on this computer")
	}
	a.mu.Unlock()
	if res, ok := a.byRules(p, time.Now()); ok {
		return res
	}
	a.mu.Lock()
	if a.pending != nil {
		a.mu.Unlock()
		return deny("another request is already waiting for the owner")
	}
	a.pending = p
	a.mu.Unlock()
	a.audit.Log("grant.request", map[string]any{"limits": r.Limits, "tasks": r.Tasks}, "%s asked for permission: %s", s.name, r.Purpose)
	clear := func() {
		a.mu.Lock()
		if a.pending == p {
			a.pending = nil
		}
		a.mu.Unlock()
		a.changed()
	}
	defer clear()
	timeout := time.After(10 * time.Minute)
	for {
		select {
		case <-s.done:
			a.audit.Log("grant.dropped", nil, "%s disconnected before you answered.", s.name)
			return deny("disconnected")
		case <-timeout:
			a.audit.Log("grant.denied", nil, "The request from %s timed out without an answer.", s.name)
			return deny("no answer from the owner")
		case d := <-p.answered:
			if !d.Approve {
				a.audit.Log("grant.denied", nil, "You said no to %s.", s.name)
				return deny("the owner said no")
			}
			res, err := a.approve(p, d)
			if err == nil {
				return res
			}
			a.mu.Lock()
			p.Error, p.Working = err.Error(), ""
			a.mu.Unlock()
			a.changed()
		}
	}
}

func (a *App) setWorking(p *Pending, s string) {
	a.mu.Lock()
	p.Working, p.Error = s, ""
	a.mu.Unlock()
	a.changed()
}

func (a *App) approve(p *Pending, d Decision) (GrantResult, error) {
	lim, err := normalizeLimits(p.Req.Limits, d.Limits, a.info)
	if err != nil {
		return GrantResult{}, err
	}
	if lim.Tier == "container" {
		lim.GPU = lim.GPU && containerGPU(a.info.GPUs)
		if a.engine == "" {
			return GrantResult{}, errors.New("Docker or Podman is not running. Start it, or accept the weaker isolation below.")
		}
		missing := missingImages(a.engine, p.Req)
		a.mu.Lock()
		p.Missing = missing // so the page shows the download box
		a.mu.Unlock()
		if len(p.Missing) > 0 {
			if !d.Download {
				return GrantResult{}, fmt.Errorf("this needs %s, which is not on this computer. Tick the download box to allow it.", strings.Join(p.Missing, " and "))
			}
			for _, img := range p.Missing {
				a.setWorking(p, "Downloading "+img+" …")
				a.audit.Log("image.download", nil, "You allowed a one-time download of the job image %s.", img)
				if err := fetchImage(a.engine, img, containerGPU(a.info.GPUs)); err != nil {
					a.audit.Log("image.failed", nil, "Downloading %s failed: %v", img, err)
					return GrantResult{}, err
				}
			}
			p.Missing = nil
		}
	} else if lim.Tier == "sandbox" {
		if !p.Box {
			return GrantResult{}, errors.New("this request cannot run in the safety box")
		}
		if p.Kit == "python" {
			lim.GPU = lim.GPU && p.Card != ""
		}
		if p.Pack && !lim.GPU || p.PackCard && lim.GPU {
			if !d.Download {
				return GrantResult{}, fmt.Errorf("this needs %s. Tick the download box to allow it.", kitTitle[p.Kit])
			}
			a.audit.Log("tools.download", nil, "You allowed a one-time download of %s.", kitTitle[p.Kit])
			install := map[string]func(func(string)) error{"blender": a.installBlender, "python": func(say func(string)) error { return a.installKit(lim.GPU, say) }}[p.Kit]
			if err := install(func(s string) { a.setWorking(p, s) }); err != nil {
				a.audit.Log("tools.failed", nil, "Downloading %s failed: %v", kitTitle[p.Kit], err)
				return GrantResult{}, err
			}
			a.mu.Lock()
			p.Pack, p.PackCard = false, p.PackCard && !lim.GPU
			a.mu.Unlock()
			defer a.refreshTools()
		}
		lim.Network = []string{}
		if p.Kit == "python" && lim.GPU {
			a.mu.Lock()
			g := trainCard(a.info.GPUs)
			a.mu.Unlock()
			if g != nil {
				if _, tested := a.cardResult(*g); !tested {
					a.setWorking(p, "Trying a moment of training on the "+g.Name+" …")
					defer a.refreshTools()
				}
			}
			lim.GPU = g != nil && a.cardWorks(*g, lim.MemoryMB)
		}
	} else if len(p.Req.Limits.Network) > 0 {
		lim.Network = p.Req.Limits.Network // cannot be enforced in this tier; recorded as open below
	}
	g := &Grant{ID: newID(), Device: p.Device, Purpose: p.Req.Purpose, Limits: lim, Reconnect: d.Reconnect, ByRules: d.byRules}
	g.dir = filepath.Join(a.scratch, g.ID)
	if err := os.MkdirAll(g.dir, 0o755); err != nil {
		return GrantResult{}, err
	}
	if lim.Workspace {
		if d.Folder == "" {
			os.RemoveAll(g.dir)
			return GrantResult{}, errors.New("pick the project folder to copy, or untick it")
		}
		a.setWorking(p, "Copying the folder …")
		ws, err := copyIn(d.Folder, filepath.Join(g.dir, "repo"), filepath.Join(g.dir, "base"), int64(lim.DiskMB)<<20)
		if err != nil {
			os.RemoveAll(g.dir)
			return GrantResult{}, err
		}
		g.ws, g.Folder, g.Skipped = ws, ws.Source, len(ws.Skipped)
		a.audit.Log("workspace.copy", map[string]any{"files": len(ws.hashes), "skipped": ws.Skipped}, "Copied %d files (%.1f MB) from %s for Capri to work on. The originals are not shared. %d files were left out.", len(ws.hashes), float64(ws.Bytes)/1e6, ws.Source, len(ws.Skipped))
	}
	g.ExpiresAt = time.Now().Add(time.Duration(lim.Minutes) * time.Minute)
	g.timer = time.AfterFunc(time.Until(g.ExpiresAt), func() {
		if g.ByRules {
			a.revoke(g.ID, whyHours)
		} else {
			a.revoke(g.ID, "the time you allowed ran out")
		}
	})
	a.mu.Lock()
	if p.refused {
		a.mu.Unlock()
		g.timer.Stop()
		os.RemoveAll(g.dir)
		a.audit.Log("grant.denied", nil, "You said no to %s.", p.Name)
		return GrantResult{Status: "denied", Reason: "the owner said no"}, nil
	}
	if a.stopped || p.sess.closed() {
		a.mu.Unlock()
		g.timer.Stop()
		os.RemoveAll(g.dir)
		return GrantResult{Status: "denied", Reason: "stopped or disconnected"}, nil
	}
	a.grants[g.ID] = g
	a.mu.Unlock()
	a.audit.Log("grant.approved", map[string]any{"limits": lim, "folder": g.Folder}, "%s %s: %s", map[bool]string{true: "Your rules allowed", false: "You allowed"}[d.byRules], p.Name, describe(lim, g))
	res := GrantResult{Status: "approved", GrantID: g.ID, ExpiresAt: g.ExpiresAt.Unix(), Limits: &lim, Reconnect: g.Reconnect}
	if lim.Model {
		res.Models = listModels(a.cfg.ModelURL)
	}
	return res, nil
}

func describe(l Limits, g *Grant) string {
	s := fmt.Sprintf("%.4g CPU cores, %d MB memory, %d MB disk, until %s", l.CPUs, l.MemoryMB, l.DiskMB, g.ExpiresAt.Format("15:04"))
	if l.GPU {
		s += ", the GPU"
	}
	if l.Model {
		s += ", your local AI model"
	}
	if g.Folder != "" {
		s += ", a copy of " + g.Folder
	}
	if l.Tier == "process" {
		return s + ". WEAK ISOLATION: jobs run as your user, with network access and the ability to read your files."
	}
	if l.Tier == "sandbox" {
		return s + ". Network off. Jobs run in Capri's safety box."
	}
	if len(l.Network) == 0 {
		return s + ". Network off. Jobs run in a container."
	}
	return s + ". Network only to " + strings.Join(l.Network, ", ") + ". Jobs run in a container."
}

// revoke ends a permission now: stops its jobs, deletes its scratch folder, tells Capri.
func (a *App) revoke(id, why string) {
	a.mu.Lock()
	g := a.grants[id]
	if g == nil {
		a.mu.Unlock()
		return
	}
	delete(a.grants, id)
	g.timer.Stop()
	s := a.sessions[g.Device]
	var kill []*JobView
	for _, j := range a.jobs {
		if j.grant == g && j.active() {
			j.stopWhy = why
			kill = append(kill, j)
		}
	}
	busy := g.busy
	a.mu.Unlock()
	for _, j := range kill {
		if j.proc != nil {
			j.proc.Kill()
		}
	}
	if !busy {
		os.RemoveAll(g.dir)
	}
	if why != "Capri was unplugged" { // after a pulled cable they are kept, so sending can carry on
		os.RemoveAll(a.uploadDir(g.Device))
	}
	a.audit.Log("grant.ended", nil, "Permission ended: %s.", why)
	if s != nil {
		s.conn.Send("grant.revoked", "", map[string]any{"grant_id": id, "reason": why}, nil)
	}
}

// killSwitch stops everything and keeps it stopped until the owner turns Capri back on.
func (a *App) killSwitch() {
	a.mu.Lock()
	a.stopped = true
	var ids []string
	for id := range a.grants {
		ids = append(ids, id)
	}
	if a.pending != nil {
		select {
		case a.pending.answered <- Decision{}:
		default:
		}
	}
	a.mu.Unlock()
	a.audit.Log("kill", nil, "You pressed Stop everything.")
	a.rulesOff("")
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Go(func() { a.revoke(id, "you pressed Stop everything") })
	}
	wg.Wait()
	a.stopTail()
	a.mu.Lock()
	ss := a.sessions
	a.sessions = map[string]*Session{}
	a.mu.Unlock()
	for _, s := range ss {
		s.Close()
	}
	a.changed()
}

func (a *App) resumeFromStop() {
	a.mu.Lock()
	a.stopped = false
	a.mu.Unlock()
	a.startTail()
	a.audit.Log("unkill", nil, "You turned Capri back on. Earlier permissions stay cancelled.")
}

func (a *App) pauseJob(id string, pause bool) error {
	a.mu.Lock()
	var j *JobView
	for _, x := range a.jobs {
		if x.ID == id && x.active() {
			j = x
		}
	}
	if j == nil || j.proc == nil {
		a.mu.Unlock()
		return errors.New("that job is not running")
	}
	proc := j.proc
	a.mu.Unlock()
	var err error
	if pause {
		err = proc.Pause()
	} else {
		err = proc.Resume()
	}
	if err != nil {
		return err
	}
	a.mu.Lock()
	j.State = map[bool]string{true: "paused", false: "running"}[pause]
	a.mu.Unlock()
	a.audit.Log("job.pause", nil, "You %s “%s”.", map[bool]string{true: "paused", false: "resumed"}[pause], j.Title)
	return nil
}

func (a *App) decidePatch(id string, apply bool) error {
	a.mu.Lock()
	var p *Patch
	for _, x := range a.patches {
		if x.ID == id && x.State == "waiting" {
			p = x
		}
	}
	if p == nil {
		a.mu.Unlock()
		return errors.New("that change is no longer waiting")
	}
	p.State = "working"
	a.mu.Unlock()
	state := "rejected"
	if apply {
		if err := p.apply(filepath.Join(a.dir, "backups")); err != nil {
			a.mu.Lock()
			p.State = "waiting"
			a.mu.Unlock()
			return err
		}
		state = "applied"
	}
	a.mu.Lock()
	p.State = state
	ss := []*Session{}
	for _, s := range a.sessions {
		ss = append(ss, s)
	}
	a.mu.Unlock()
	if apply {
		a.audit.Log("patch.applied", map[string]any{"files": p.Changes}, "You approved Capri's changes to %d files in %s. Backups of the old versions were kept.", len(p.Changes), p.Folder)
	} else {
		a.audit.Log("patch.rejected", nil, "You turned down Capri's changes. Your files were not touched.")
	}
	for _, s := range ss {
		s.conn.Send("patch.reviewed", "", map[string]any{"patch_id": id, "job_id": p.JobID, "state": state}, nil)
	}
	return nil
}

func (a *App) forget(fp string) {
	a.setAway(fp, false)
	a.mu.Lock()
	d, ok := a.cfg.Trusted[fp]
	delete(a.cfg.Trusted, fp)
	a.cfg.save()
	var ids []string
	for id, g := range a.grants {
		if g.Device == fp {
			ids = append(ids, id)
		}
	}
	s := a.sessions[fp]
	delete(a.sessions, fp)
	a.declined[fp] = true // removing it must not bring the question straight back
	a.mu.Unlock()
	for _, id := range ids {
		a.revoke(id, "you removed this Capri")
	}
	if s != nil {
		s.conn.Send("pair.forgotten", "", map[string]any{}, nil)
		s.Close()
	}
	if ok {
		a.audit.Log("pair.forgot", nil, "You removed %s. It has to pair again before it can ask for anything.", d.Name)
	}
}

// ---- what the character should be doing ----

func (a *App) capriState() (state, text string, progress *float64) {
	if a.stopped {
		return "sleeping", "Stopped. Capri can't do anything here until you turn it back on.", nil
	}
	if a.pending != nil {
		return "asking", a.pending.Name + " is asking for permission.", nil
	}
	for _, j := range a.jobs {
		if !j.active() {
			continue
		}
		switch {
		case j.State == "paused":
			return "sleeping", "Paused: " + j.Title, nil
		case j.Kind == "train":
			return "training", j.Title, j.Progress
		}
		return "working", j.Title, j.Progress
	}
	if time.Now().Before(a.flashEnd) {
		return a.flash, map[string]string{"success": "Finished.", "error": "That job didn't finish."}[a.flash], nil
	}
	for _, s := range a.sessions {
		if s.pair != nil {
			if s.pair.Code != "" && !s.pair.mine {
				return "asking", "Capri wants to connect.", nil
			}
			return "listening", "Connecting to Capri.", nil
		}
		if s.thinking {
			return "thinking", "Capri is planning.", nil
		}
	}
	for _, s := range a.sessions {
		if s.paired {
			return "connected", s.name + " is connected. It can't do anything until you approve a request.", nil
		}
	}
	if len(a.sessions) > 0 {
		return "listening", "A Capri you haven't paired with is nearby.", nil
	}
	return "idle", "Looking for Capri. Use the same Wi-Fi or a cable, or add its address below.", nil
}
