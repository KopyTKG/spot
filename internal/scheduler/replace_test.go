package scheduler

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

func replacing(r *protocol.Request) { r.Replace = true }

func code(j *Job) int {
	select {
	case r := <-j.Reply:
		return r.Code
	default:
		return -1
	}
}

// A replacing request takes the place of the dialog on screen and the ones
// under it, which are cancelled; the window is never released; what waits keeps
// waiting, after it (#74).
func TestReplace(t *testing.T) {
	s, p, _ := newTestScheduler()
	menu, under, waiting := mkJob("menu"), mkJob("sub", sub), mkJob("waiting")
	s.Enqueue(menu)
	s.Enqueue(under)
	s.Enqueue(waiting)
	p.take()
	launcher := mkJob("launcher", replacing)
	s.Enqueue(launcher)
	if got := p.take(); got != "retire:menu retire:sub present:launcher" {
		t.Errorf("got %q", got)
	}
	if s.Cur != launcher || code(menu) != protocol.ExitCancelled || code(under) != protocol.ExitCancelled || code(waiting) != -1 {
		t.Errorf("cur %v, menu %d, sub %d, waiting %d", s.Cur.req.Config, code(menu), code(under), code(waiting))
	}
	s.Complete(launcher, protocol.Response{})
	if got := p.take(); got != "retire:launcher present:waiting" {
		t.Errorf("then: %q", got)
	}
}

// replace = true in the config does the same; with nothing showing it is an
// ordinary request.
func TestReplaceFromTheConfig(t *testing.T) {
	s, p, _ := newTestScheduler()
	cfg := func(j *Job) *Job { j.Cfg = &config.Config{Replace: true}; return j }
	first := cfg(mkJob("a"))
	s.Enqueue(first)
	if got := p.take(); got != "present:a" {
		t.Errorf("%q", got)
	}
	s.Enqueue(cfg(mkJob("b")))
	if got := p.take(); got != "retire:a present:b" || code(first) != protocol.ExitCancelled {
		t.Errorf("%q", got)
	}
}

// With toggle too, the same keybind again closes it; another replaces it. A
// --sub request covers it, as ever.
func TestReplaceWithToggleAndSub(t *testing.T) {
	s, p, _ := newTestScheduler()
	both := func(name string) *Job {
		j := mkJob(name)
		j.Cfg = &config.Config{Replace: true, Toggle: true}
		return j
	}
	s.Enqueue(both("menu"))
	s.Enqueue(both("launcher"))
	p.take()
	s.Enqueue(both("launcher"))
	if got := p.take(); got != "retire:launcher conceal" || s.Cur != nil {
		t.Errorf("again: %q", got)
	}
	s.Enqueue(both("menu"))
	p.take()
	s.Enqueue(mkJob("over", sub, replacing))
	if got := p.take(); got != "suspend:menu present:over" {
		t.Errorf("sub: %q", got)
	}
}

// A dialog running a command or a mod call is not replaced: what it runs would
// go on unheard. The request waits its turn.
func TestReplaceWaitsForABusyDialog(t *testing.T) {
	s, p, _ := newTestScheduler()
	busy := mkJob("busy")
	s.Enqueue(busy)
	p.busy = map[*Job]bool{busy: true}
	p.take()
	launcher := mkJob("launcher", replacing)
	s.Enqueue(launcher)
	if got := p.take(); got != "" || code(busy) != -1 {
		t.Errorf("%q, busy %d", got, code(busy))
	}
	s.Complete(busy, protocol.Response{})
	if got := p.take(); got != "retire:busy present:launcher" {
		t.Errorf("then: %q", got)
	}
}

// The same config asked for again (a held-down key) is not built anew.
func TestReplaceTheSameIsNotRebuilt(t *testing.T) {
	s, p, _ := newTestScheduler()
	first := mkJob("launcher", replacing)
	s.Enqueue(first)
	p.take()
	again := mkJob("launcher", replacing)
	s.Enqueue(again)
	if got := p.take(); got != "" || code(again) != protocol.ExitCancelled || s.Cur != first {
		t.Errorf("%q", got)
	}
}

// Replacing a dialog opened from a menu, under a --sub dialog: everything on
// screen goes, parents before what they opened, each answered once.
func TestReplaceANestedStack(t *testing.T) {
	s, p, _ := newTestScheduler()
	menu, child, over := mkJob("menu"), mkJob("child"), mkJob("over", sub)
	s.Enqueue(menu)
	if !s.Nest(menu, child) {
		t.Fatal("not nested")
	}
	s.Enqueue(over)
	p.take()
	s.Enqueue(mkJob("launcher", replacing))
	if got := p.take(); got != "retire:menu retire:child retire:over present:launcher" {
		t.Errorf("%q", got)
	}
	for _, j := range []*Job{menu, child, over} {
		if c := code(j); c != protocol.ExitCancelled || code(j) != -1 {
			t.Errorf("%s: %d", j.req.Config, c)
		}
	}
	if len(s.stack) != 0 {
		t.Errorf("stack %d", len(s.stack))
	}
}

// A full stack does not keep a replace out: it is what goes.
func TestReplaceAFullStack(t *testing.T) {
	s, p, _ := newTestScheduler()
	s.Enqueue(mkJob("base"))
	for range maxWaiting {
		s.Enqueue(mkJob("over", sub))
	}
	p.take()
	s.Enqueue(mkJob("launcher", replacing))
	if s.Cur == nil || s.Cur.req.Config != "launcher" || len(s.stack) != 0 {
		t.Errorf("cur %v, stack %d", s.Cur, len(s.stack))
	}
}

// A toggle dialog covered by a --sub dialog closes with it when asked again.
func TestToggleUnderASubDialog(t *testing.T) {
	s, p, _ := newTestScheduler()
	launcher := toggleJob("launcher")
	s.Enqueue(launcher)
	s.Enqueue(mkJob("over", sub))
	p.take()
	s.Enqueue(toggleJob("launcher"))
	if got := p.take(); got != "retire:launcher retire:over conceal" || s.Cur != nil || code(launcher) != protocol.ExitCancelled {
		t.Errorf("%q", got)
	}
}
