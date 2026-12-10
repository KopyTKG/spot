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
