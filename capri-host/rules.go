package main

// Standing rules: the owner sets hours and limits once for a Capri they have paired with, and renders inside
// them start without a click. Only this computer's own page can set them, they cover only jobs that fit the
// safety box, they end by themselves, and stopping anything by hand switches them off.

import (
	"errors"
	"fmt"
	"time"
)

type Rules struct {
	On       bool      `json:"on"`
	AllDay   bool      `json:"all_day"`
	From     int       `json:"from"` // minutes after midnight, this computer's own clock
	To       int       `json:"to"`   // earlier than From means the next morning
	Until    time.Time `json:"until"`
	CPUs     float64   `json:"cpus"`
	MemoryMB int       `json:"memory_mb"`
	DiskMB   int       `json:"disk_mb"`
	GPU      bool      `json:"gpu"`
	Idle     int       `json:"idle"`     // only after nobody has touched the computer for this many minutes; 0 is off
	Download bool      `json:"download"` // may fetch Blender once if it is missing
	Python   bool      `json:"python"`   // also training and Python programs, fetching the training kit once; rules made before this existed only cover renders
	KitMB    int       `json:"kit_mb"`   // the largest training kit download the owner was shown and agreed to
}

const (
	maxRuleDays = 90
	shortest    = 5 * time.Minute // not worth starting for less
	// Capri knows these two and waits instead of giving up
	whyHours = "outside the hours set on this computer"
	whyInUse = "someone is using this computer"
)

var idleFor = userIdle // tests replace it

func (r *Rules) check(info HostInfo, now time.Time) error {
	if !r.On {
		return nil
	}
	if !r.AllDay && (r.From < 0 || r.From > 1439 || r.To < 0 || r.To > 1439 || r.From == r.To) {
		return errors.New("pick a start and an end time that are different")
	}
	if !r.Until.After(now) || r.Until.After(now.AddDate(0, 0, maxRuleDays+1)) {
		return fmt.Errorf("the rules can last at most %d days", maxRuleDays)
	}
	if r.Idle < 0 || r.Idle > 240 {
		return errors.New("the quiet time must be between 0 and 240 minutes")
	}
	_, err := normalizeLimits(Limits{}, Limits{CPUs: r.CPUs, MemoryMB: r.MemoryMB, DiskMB: r.DiskMB, Minutes: 60, Tier: "sandbox"}, info)
	return err
}

// window says until when Capri may work now, or, when it may not, when it next may. Two zero times mean never.
func (r *Rules) window(now time.Time) (end, next time.Time) {
	if !r.On || !now.Before(r.Until) {
		return
	}
	if r.AllDay {
		return r.Until, next
	}
	y, m, d := now.Date()
	for day := -1; day <= 2; day++ {
		start := time.Date(y, m, d+day, 0, r.From, 0, 0, now.Location())
		stop := time.Date(y, m, d+day, 0, r.To, 0, 0, now.Location())
		if r.To < r.From {
			stop = time.Date(y, m, d+day+1, 0, r.To, 0, 0, now.Location())
		}
		if stop.After(r.Until) {
			stop = r.Until
		}
		if !now.Before(start) && stop.Sub(now) >= shortest {
			return stop, time.Time{}
		}
		if start.After(now) && start.Before(r.Until) {
			return time.Time{}, start
		}
	}
	return
}

func (a *App) rulesFor(fp string) *Rules {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r := a.cfg.Trusted[fp].Rules; r != nil {
		c := *r
		return &c
	}
	return nil
}

// byRules answers a request without the owner. ok is false when the rules don't cover it and a person must be asked.
func (a *App) byRules(p *Pending, now time.Time) (res GrantResult, ok bool) {
	r := a.rulesFor(p.Device)
	if r == nil || !p.Box || p.Req.Limits.Model || p.Kit == "python" && !r.Python || p.Kit != "python" && p.Pack && !r.Download {
		return res, false
	}
	gpu, agreed := r.GPU, max(r.KitMB, 170) // rules made before there were two kits were shown the small one
	if p.Kit == "python" {
		gpu = gpu && p.Card != "" && !(p.PackCard && p.KitMB[1] > agreed)
		if !gpu && p.Pack && p.KitMB[0] > agreed {
			return res, false
		}
	}
	later := func(at time.Time, why string) (GrantResult, bool) {
		return GrantResult{Status: "later", Reason: why, RetryAt: at.Unix()}, true
	}
	end, next := r.window(now)
	if end.IsZero() && next.IsZero() {
		return res, false // switched off or ended
	}
	if end.IsZero() {
		return later(next, whyHours)
	}
	if quiet := time.Duration(r.Idle) * time.Minute; quiet > 0 {
		if idle := idleFor(); idle < quiet {
			return later(now.Add(quiet-idle), whyInUse)
		}
	}
	a.mu.Lock()
	busy := a.pending != nil || a.starting
	for range a.grants {
		busy = true
	}
	if !busy {
		a.starting = true
	}
	a.mu.Unlock()
	if busy {
		return later(now.Add(time.Minute), "this computer is already busy")
	}
	defer func() { a.mu.Lock(); a.starting = false; a.mu.Unlock() }()
	q := p.Req.Limits
	lim := Limits{CPUs: min(q.CPUs, r.CPUs), MemoryMB: min(q.MemoryMB, r.MemoryMB), DiskMB: min(q.DiskMB, r.DiskMB), Minutes: min(q.Minutes, int(end.Sub(now)/time.Minute)), GPU: gpu, Tier: "sandbox"}
	res, err := a.approve(p, Decision{Approve: true, Limits: lim, Reconnect: true, Download: r.Download || p.Kit == "python", byRules: true})
	if err != nil {
		a.audit.Log("grant.denied", nil, "Your rules allowed %s, but it could not start: %v", p.Name, err)
		return GrantResult{Status: "denied", Reason: err.Error()}, true
	}
	return res, true
}

// enforceRules ends work the moment the rules no longer allow it.
func (a *App) enforceRules(now time.Time) {
	type running struct{ id, fp string }
	var all []running
	a.mu.Lock()
	for id, g := range a.grants {
		if g.ByRules {
			all = append(all, running{id, g.Device})
		}
	}
	a.mu.Unlock()
	for _, g := range all {
		r := a.rulesFor(g.fp)
		if r == nil || !r.On {
			a.revoke(g.id, "you switched the rules off")
		} else if r.Idle > 0 && idleFor() < 30*time.Second {
			a.revoke(g.id, whyInUse)
		} else if !r.allows(now) {
			a.revoke(g.id, whyHours)
		}
	}
}

// allows is window without the "not worth starting" margin, for work that is already running.
func (r *Rules) allows(now time.Time) bool {
	if r.AllDay {
		return now.Before(r.Until)
	}
	m := now.Hour()*60 + now.Minute()
	in := m >= r.From && m < r.To
	if r.To < r.From {
		in = m >= r.From || m < r.To
	}
	return in && now.Before(r.Until)
}

func (a *App) setRules(fp string, r Rules) error {
	a.mu.Lock()
	d, ok := a.cfg.Trusted[fp]
	err := r.check(a.info, time.Now())
	if !ok {
		err = errors.New("that Capri is not paired with this computer")
	} else if !boxAvailable && r.On {
		err = errors.New("rules need the safety box, which is only on Windows for now")
	}
	if err != nil {
		a.mu.Unlock()
		return err
	}
	d.Rules = &r
	a.cfg.Trusted[fp] = d
	err = a.cfg.save()
	if s := a.sessions[fp]; s != nil && s.paired {
		go s.conn.Send("host.info", "", a.info, nil) // so a waiting Capri asks again now
	}
	a.mu.Unlock()
	if r.On {
		a.audit.Log("rules.set", map[string]any{"rules": r}, "You let %s render here without asking: %s.", d.Name, r.describe())
	} else {
		a.audit.Log("rules.off", nil, "You switched off the rules for %s. It has to ask each time.", d.Name)
	}
	a.enforceRules(time.Now())
	return err
}

func (r *Rules) describe() string {
	s := "at any time"
	if !r.AllDay {
		s = fmt.Sprintf("from %02d:%02d to %02d:%02d", r.From/60, r.From%60, r.To/60, r.To%60)
	}
	if r.Idle > 0 {
		s += fmt.Sprintf(", after %d quiet minutes", r.Idle)
	}
	s += fmt.Sprintf(", up to %.4g CPU cores and %d MB memory", r.CPUs, r.MemoryMB)
	if r.GPU {
		s += " and the GPU"
	}
	return s + ", until " + r.Until.Format("2 Jan 2006")
}

// rulesOff is called when the owner stops something by hand. An empty fp means every Capri.
func (a *App) rulesOff(fp string) {
	a.mu.Lock()
	n := 0
	for k, d := range a.cfg.Trusted {
		if (fp == "" || k == fp) && d.Rules != nil && d.Rules.On {
			r := *d.Rules
			r.On = false
			d.Rules = &r
			a.cfg.Trusted[k] = d
			n++
		}
	}
	if n > 0 {
		a.cfg.save()
	}
	a.mu.Unlock()
	if n > 0 {
		a.audit.Log("rules.off", nil, "Because you stopped it, Capri has to ask each time again.")
	}
}

// byHand notes that the owner ended a permission or job that rules had started.
func (a *App) byHand(grant, job string) {
	a.mu.Lock()
	fp := ""
	if g := a.grants[grant]; g != nil && g.ByRules {
		fp = g.Device
	}
	for _, j := range a.jobs {
		if j.ID == job && j.grant != nil && j.grant.ByRules && j.active() {
			fp = j.grant.Device
		}
	}
	a.mu.Unlock()
	if fp != "" {
		a.rulesOff(fp)
	}
}
