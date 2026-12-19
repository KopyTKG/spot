package scheduler

import (
	"testing"

	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// A replacing key pressed again and again while the dialog on screen runs its
// command waits as one request, not one per press.
func TestReplaceAskedAgainWhileBusyWaitsOnce(t *testing.T) {
	s, p, _ := newTestScheduler()
	busy := mkJob("busy")
	s.Enqueue(busy)
	p.busy = map[*Job]bool{busy: true}
	first, second, third := mkJob("menu", replacing), mkJob("menu", replacing), mkJob("menu", replacing)
	for _, j := range []*Job{first, second, third} {
		s.Enqueue(j)
	}
	if code(second) != protocol.ExitCancelled || code(third) != protocol.ExitCancelled || len(s.queue) != 1 {
		t.Fatalf("again: %d %d, waiting %d", code(second), code(third), len(s.queue))
	}
	p.take()
	s.Complete(busy, protocol.Response{})
	if got := p.take(); got != "retire:busy present:menu" || len(s.queue) != 0 {
		t.Errorf("then %q, waiting %d", got, len(s.queue))
	}
}

// A replacing request that waited for a command that then failed (the dialog
// stays, on_error = "show") replaces the dialog once the command is over; one
// asked for later gives the earlier its place, as it would have replaced it.
func TestReplaceWaitsForTheCommandNotTheDialog(t *testing.T) {
	s, p, _ := newTestScheduler()
	busy := mkJob("busy")
	s.Enqueue(busy)
	p.busy = map[*Job]bool{busy: true}
	queued := mkJob("queued")
	s.Enqueue(queued)
	b, c := mkJob("b", replacing), mkJob("c", replacing)
	s.Enqueue(b)
	s.Enqueue(c)
	if code(b) != protocol.ExitCancelled || code(c) != -1 {
		t.Fatalf("b %d c %d", code(b), code(c))
	}
	p.take()
	s.Ready() // still busy
	if got := p.take(); got != "" {
		t.Fatalf("busy: %q", got)
	}
	p.busy[busy] = false
	s.Ready()
	if got := p.take(); got != "retire:busy present:c" || code(busy) != protocol.ExitCancelled {
		t.Errorf("ready: %q, busy %d", got, code(busy))
	}
	if len(s.queue) != 1 || s.queue[0] != queued {
		t.Errorf("what waited its turn should still wait: %v", s.queue)
	}
}

// A dialog covered by a --sub dialog is cancelled by a replace too, so a
// command it runs holds the replace as one on top would.
func TestReplaceWaitsForABusyCoveredDialog(t *testing.T) {
	s, p, _ := newTestScheduler()
	under := mkJob("under")
	s.Enqueue(under)
	top := mkJob("top", sub)
	s.Enqueue(top)
	p.busy = map[*Job]bool{under: true}
	rep := mkJob("rep", replacing)
	s.Enqueue(rep)
	if code(under) != -1 || code(top) != -1 || s.Cur != top {
		t.Fatalf("under %d top %d", code(under), code(top))
	}
	p.busy[under] = false
	s.Ready()
	if s.Cur != rep || code(under) != protocol.ExitCancelled || code(top) != protocol.ExitCancelled {
		t.Errorf("ready: cur %v, under %d top %d", s.Cur, code(under), code(top))
	}
}

// When the --sub dialog on top closes, a replace that waited for the busy one
// under it goes as soon as that one is no longer busy, also if it already is.
func TestReplaceGoesWhenTheSubCloses(t *testing.T) {
	s, p, _ := newTestScheduler()
	under := mkJob("under")
	s.Enqueue(under)
	top := mkJob("top", sub)
	s.Enqueue(top)
	p.busy = map[*Job]bool{top: true}
	rep := mkJob("rep", replacing)
	s.Enqueue(rep)
	p.busy[top] = false
	s.Complete(top, protocol.Response{}) // it answered
	if s.Cur != rep || code(under) != protocol.ExitCancelled {
		t.Errorf("cur %v, under %d", s.Cur, code(under))
	}
}

// The toggle key pressed while the dialog runs its command is let go: closing
// it would tell its caller "cancelled" while the command goes on.
func TestToggleLeavesABusyDialog(t *testing.T) {
	for _, covered := range []bool{false, true} {
		s, p, _ := newTestScheduler()
		a := toggleJob("launcher")
		s.Enqueue(a)
		if covered {
			s.Enqueue(mkJob("over", sub))
		}
		p.busy = map[*Job]bool{a: true}
		p.take()
		again := toggleJob("launcher")
		s.Enqueue(again)
		if got := p.take(); got != "" || code(a) != -1 || code(again) != protocol.ExitCancelled {
			t.Errorf("covered %v: %q, open %d, again %d", covered, got, code(a), code(again))
		}
		p.busy[a] = false
		s.Enqueue(toggleJob("launcher"))
		if code(a) != protocol.ExitCancelled {
			t.Errorf("covered %v: once idle the key closes it: %d", covered, code(a))
		}
	}
}

// A busy dialog under a --sub one that ends (its caller gone) no longer holds a
// replace: it goes then, not when the one on top closes.
func TestReplaceGoesWhenTheBusyCoveredDialogEnds(t *testing.T) {
	s, p, _ := newTestScheduler()
	under, top := mkJob("under"), mkJob("top", sub)
	s.Enqueue(under)
	s.Enqueue(top)
	p.busy = map[*Job]bool{under: true}
	rep := mkJob("rep", replacing)
	s.Enqueue(rep)
	s.Complete(under, protocol.Response{Code: protocol.ExitCancelled})
	if s.Cur != rep || code(top) != protocol.ExitCancelled || len(s.queue) != 0 {
		t.Errorf("cur %v, top %d, waiting %d", s.Cur, code(top), len(s.queue))
	}
}

// With as many waiting as may, a replace still takes the place of one that
// waits already.
func TestAFullQueueTakesALaterReplace(t *testing.T) {
	s, p, _ := newTestScheduler()
	busy := mkJob("busy")
	s.Enqueue(busy)
	p.busy = map[*Job]bool{busy: true}
	for range maxWaiting - 1 {
		s.Enqueue(mkJob("queued"))
	}
	b, c := mkJob("b", replacing), mkJob("c", replacing)
	s.Enqueue(b)
	s.Enqueue(c)
	if code(b) != protocol.ExitCancelled || code(c) != -1 || len(s.queue) != maxWaiting || s.queue[0] != c {
		t.Errorf("b %d, c %d, waiting %d", code(b), code(c), len(s.queue))
	}
}
