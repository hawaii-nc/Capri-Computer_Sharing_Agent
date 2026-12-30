package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const pal = "0123456789abcdef0123456789abcdef"

func at(day, hour, min int) time.Time { return time.Date(2027, 1, day, hour, min, 0, 0, time.Local) }

func TestRuleHours(t *testing.T) {
	night := &Rules{On: true, From: 22 * 60, To: 8 * 60, Until: at(10, 3, 0)}
	day := &Rules{On: true, From: 9 * 60, To: 17 * 60, Until: at(10, 0, 0)}
	for _, c := range []struct {
		r         *Rules
		now       time.Time
		end, next time.Time
	}{
		{night, at(5, 23, 0), at(6, 8, 0), time.Time{}},
		{night, at(6, 2, 0), at(6, 8, 0), time.Time{}},
		{night, at(6, 12, 0), time.Time{}, at(6, 22, 0)},
		{night, at(6, 7, 57), time.Time{}, at(6, 22, 0)}, // three minutes is not worth starting for
		{night, at(9, 23, 0), at(10, 3, 0), time.Time{}}, // cut short by the last day
		{night, at(10, 4, 0), time.Time{}, time.Time{}},
		{day, at(5, 8, 0), time.Time{}, at(5, 9, 0)},
		{day, at(5, 12, 0), at(5, 17, 0), time.Time{}},
		{day, at(9, 18, 0), time.Time{}, time.Time{}}, // tomorrow's hours are past the end
		{&Rules{On: false, AllDay: true, Until: at(9, 0, 0)}, at(5, 0, 0), time.Time{}, time.Time{}},
	} {
		if end, next := c.r.window(c.now); !end.Equal(c.end) || !next.Equal(c.next) {
			t.Errorf("%v at %v: got %v, %v", c.r.describe(), c.now, end, next)
		}
	}
	if !night.allows(at(6, 7, 57)) || night.allows(at(6, 8, 0)) || day.allows(at(5, 17, 0)) {
		t.Error("running work ends at the wrong time")
	}
}

func ruled(t *testing.T, r Rules) (*App, *Pending) {
	if !boxAvailable {
		t.Skip("rules need the safety box")
	}
	a := newTestApp(t)
	os.MkdirAll(a.blenderPack(), 0o755)
	os.WriteFile(filepath.Join(a.blenderPack(), "blender.exe"), []byte("x"), 0o755)
	a.cfg.Trusted[pal] = Device{Name: "Pal"}
	if err := a.setRules(pal, r); err != nil {
		t.Fatal(err)
	}
	return a, &Pending{ID: "p", Device: pal, Name: "Pal", Box: true, sess: &Session{fp: pal, done: make(chan struct{})},
		Req: GrantRequest{Purpose: "render", Limits: Limits{CPUs: 64, MemoryMB: 1 << 20, DiskMB: 900, Minutes: 480, GPU: true, Images: []string{imageBlender}, Tier: "container"}}}
}

func TestRulesApproveWithinLimitsOnly(t *testing.T) {
	old := idleFor
	defer func() { idleFor = old }()
	idleFor = func() time.Duration { return time.Hour }
	a, p := ruled(t, Rules{On: true, AllDay: true, Until: time.Now().Add(48 * time.Hour), CPUs: 2, MemoryMB: 1024, DiskMB: 500, Idle: 10})
	res, ok := a.byRules(p, time.Now())
	if !ok || res.Status != "approved" || res.Limits.CPUs != 2 || res.Limits.MemoryMB != 1024 || res.Limits.DiskMB != 500 || res.Limits.GPU || res.Limits.Tier != "sandbox" {
		t.Fatalf("%v %+v %+v", ok, res, res.Limits)
	}
	if again, _ := a.byRules(p, time.Now()); again.Status != "later" {
		t.Fatal("two jobs at once", again)
	}
	idleFor = func() time.Duration { return time.Second } // the owner sat down
	a.enforceRules(time.Now())
	if len(a.grants) != 0 {
		t.Fatal("kept going while someone uses the computer")
	}
	if res, _ := a.byRules(p, time.Now()); res.Status != "later" || res.Reason != whyInUse || res.RetryAt == 0 {
		t.Fatal(res)
	}
	idleFor = func() time.Duration { return time.Hour }
	p.Box = false // anything that does not fit the safety box needs a person
	if _, ok := a.byRules(p, time.Now()); ok {
		t.Fatal("rules covered a job outside the safety box")
	}
	p.Box = true
	p.Pack = true // Blender is missing and the owner did not allow fetching it
	if _, ok := a.byRules(p, time.Now()); ok {
		t.Fatal("rules downloaded without permission")
	}
	p.Pack = false
	p.Device = "stranger"
	if _, ok := a.byRules(p, time.Now()); ok {
		t.Fatal("rules covered another Capri")
	}
}

func TestStoppingByHandSwitchesRulesOff(t *testing.T) {
	r := Rules{On: true, AllDay: true, Until: time.Now().Add(48 * time.Hour), CPUs: 2, MemoryMB: 1024, DiskMB: 500}
	a, p := ruled(t, r)
	res, _ := a.byRules(p, time.Now())
	a.byHand(res.GrantID, "")
	a.revoke(res.GrantID, "you ended it")
	if _, ok := a.byRules(p, time.Now()); ok {
		t.Fatal("started again after the owner stopped it")
	}
	if err := a.setRules(pal, r); err != nil {
		t.Fatal(err)
	}
	a.killSwitch()
	if a.cfg.Trusted[pal].Rules.On {
		t.Fatal("Stop everything left the rules on")
	}
	if b, _ := loadConfig(a.dir); b.Trusted[pal].Rules == nil || b.Trusted[pal].Rules.On {
		t.Fatal("not saved")
	}
}

func TestBadRulesAreRefused(t *testing.T) {
	info := HostInfo{CPUs: 8, MemoryMB: 16000}
	now := time.Now()
	good := Rules{On: true, From: 60, To: 120, Until: now.AddDate(0, 0, 90), CPUs: 4, MemoryMB: 4096, DiskMB: 1000}
	if err := good.check(info, now); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Rules){
		"same times": func(r *Rules) { r.To = r.From }, "past": func(r *Rules) { r.Until = now.Add(-time.Hour) }, "too long": func(r *Rules) { r.Until = now.AddDate(1, 0, 0) },
		"cpus": func(r *Rules) { r.CPUs = 99 }, "memory": func(r *Rules) { r.MemoryMB = 1 << 20 }, "clock": func(r *Rules) { r.From = 5000 },
	} {
		r := good
		change(&r)
		if err := r.check(info, now); err == nil {
			t.Error(name, "was accepted")
		} else if strings.Contains(err.Error(), "isolation") {
			t.Error(name, err)
		}
	}
}
