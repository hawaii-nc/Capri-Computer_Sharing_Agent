package main

import "testing"

func TestTailAddr(t *testing.T) {
	for s, ok := range map[string]bool{"100.64.0.2:47800": true, "100.127.9.9:1": true, "192.168.1.5:47800": false, "8.8.8.8:47800": false, "100.128.0.1:47800": false, "evil.example:47800": false, "100.64.0.2": false, "": false} {
		if _, err := tailAddr(s); (err == nil) != ok {
			t.Error(s, err)
		}
	}
}

func TestAwayNeedsTheOwnerAndAPairedCapri(t *testing.T) {
	a := newTestApp(t)
	s := &Session{fp: pal, app: a, paired: true, done: make(chan struct{})}
	if err := a.awayOffer(s, "100.64.0.2:47800"); err != nil {
		t.Fatal(err)
	}
	if a.cfg.Away != nil || a.tail != nil {
		t.Fatal("an offer alone switched it on")
	}
	if err := a.setAway(pal, true); err == nil {
		t.Fatal("switched on for a Capri that is not paired")
	}
	a.cfg.Trusted[pal] = Device{Name: "Pal"}
	if err := a.setAway("someone else", true); err == nil {
		t.Fatal("switched on without an offer")
	}
	if err := a.setAway(pal, false); err != nil || len(a.offers) != 0 {
		t.Fatal("Not now did not clear the question", err)
	}
}
