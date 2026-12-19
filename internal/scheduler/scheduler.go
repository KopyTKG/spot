// Package scheduler decides which dialog is on screen, covered or waiting. It
// knows nothing about GTK: a Presenter does the drawing.
package scheduler

import (
	"slices"

	"gitlab.com/KopyTKG/spot/internal/backend"
	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// Job is one request on its way through the daemon.
type Job struct {
	req    protocol.Request
	Config string // the config file
	Page   string // a menu: the page asked for
	Cfg    *config.Config
	CSS    string // absolute path of the stylesheet, or ""
	Style  string // the stylesheet as read and checked when the config opened
	Env    []string
	Dir    string
	Back   *config.BackSpec
	Mods   config.ModSource       // for from, call and parse
	Reply  chan protocol.Response // buffered: the scheduler never blocks on a slow client
	// Backend is the dialog's own (nil: none); whoever built the job stops it.
	Backend *backend.Backend
	View    any // the presenter\'s widgets, set while the dialog exists

	finished bool
	parent   *Job // what it was opened from (see Nest)
	over     *Job // what it is shown on top of: its parent, or what a --sub request covered
}

// Follows records what the dialog itself knows of what comes after it: another
// dialog, or nothing at all.
func (j *Job) Follows(dialog bool) {
	j.req.Chain, j.req.Last = dialog, !dialog
}

// presenter is the window as the scheduler sees it.
type presenter interface {
	Present(j *Job)   // show j's dialog (building it) and map the window if needed
	Suspend(j *Job)   // j goes under a --sub dialog: keep its state, stop showing it
	Resume(j *Job)    // j is back on top
	Retire(j *Job)    // j is done: stop it accepting input; the window keeps showing it until replaced
	Busy(j *Job) bool // j runs its submit.exec or a mod call
	Conceal()         // hide the content, keep the surface
	Unmap()           // release the surface
}

// timers schedules the grace periods.
type timers interface {
	After(ms int, f func()) (cancel func())
}

type Scheduler struct {
	P presenter
	T timers

	Cur   *Job
	stack []*Job
	queue []*Job

	Grace, Chain int // ms: graceMs / chainMs, or what daemon.toml says

	cancelGrace func()
	quitting    bool   // opQuit received: leave once idle
	Oneshot     bool   // a single-dialog run: leave as soon as it is over
	OnIdle      func() // called when a quitting/oneshot scheduler runs out of work
}

// maxWaiting is how many dialogs may wait their turn or lie covered. Each holds
// its whole request.
const maxWaiting = 32

// Layer is the layer-shell layer j asks for: its own; else, shown on top of
// another dialog, that one's, so that it does not drop under a fullscreen
// window the other is above. "" leaves it to the daemon.
func (j *Job) Layer() string {
	for at := j; at != nil; at = at.over {
		if at.Cfg != nil && at.Cfg.Layer != "" {
			return at.Cfg.Layer
		}
	}
	return ""
}

// Enqueue takes a new request.
func (s *Scheduler) Enqueue(j *Job) {
	if s.toggled(j) || s.again(j) {
		return
	}
	waiting := len(s.queue) + len(s.stack)
	if s.Cur != nil && j.replaces() {
		// The stack goes, and so does a replacing request that waits already
		// (waitToReplace).
		waiting = 0
		for _, x := range s.queue {
			if !x.replaces() {
				waiting++
			}
		}
	}
	if waiting >= maxWaiting {
		j.finished = true
		j.Reply <- protocol.Response{Code: protocol.ExitError, Stderr: "spot: too many dialogs are already waiting\n", Fault: true, Version: protocol.Version}
		return
	}
	s.stopGrace()
	switch {
	case s.Cur == nil:
		s.show(j)
	case j.replaces() && !s.busy():
		s.replace(j)
	case j.replaces():
		s.waitToReplace(j)
	case j.req.Sub:
		s.P.Suspend(s.Cur)
		s.stack = append(s.stack, s.Cur)
		j.over = s.Cur
		s.show(j)
	default:
		s.queue = append(s.queue, j)
	}
}

// busy reports whether the dialog on screen or one it covers runs a command or
// a mod call: replacing or toggling it away would stop the command halfway, and
// a mod call would go on with its caller told "cancelled".
func (s *Scheduler) busy() bool {
	return s.Cur != nil && s.P.Busy(s.Cur) || slices.ContainsFunc(s.stack, s.P.Busy)
}

// waitToReplace holds a replacing request until nothing on screen is busy
// (Ready). It goes before the requests that wait their turn, as it would if it
// had replaced at once, and a replacing request that waited before it gives way
// to it: replacing at once, the later one would have replaced the earlier.
func (s *Scheduler) waitToReplace(j *Job) {
	cancelled := protocol.Response{Code: protocol.ExitCancelled, Version: protocol.Version}
	var earlier []*Job
	s.queue = slices.DeleteFunc(s.queue, func(x *Job) bool {
		if x.replaces() {
			earlier = append(earlier, x)
			return true
		}
		return false
	})
	s.queue = append([]*Job{j}, s.queue...)
	for _, x := range earlier {
		s.Complete(x, cancelled)
	}
}

// Ready is told that a dialog no longer runs a command or a mod call: a
// replacing request that waited for it goes now, if nothing else is busy.
func (s *Scheduler) Ready() {
	if s.Cur == nil || s.busy() || len(s.queue) == 0 || !s.queue[0].replaces() {
		return
	}
	j := s.queue[0]
	s.queue = s.queue[1:]
	s.replace(j)
}

// replaces reports whether j takes the place of what is on screen (#74). A
// --sub request covers it instead.
func (j *Job) replaces() bool {
	return !j.req.Sub && (j.req.Replace || j.Cfg != nil && j.Cfg.Replace)
}

// again answers a replacing request for the config on screen, or for the one
// already waiting to replace a busy dialog, (a held-down key) as cancelled: it
// would only build the same dialog anew, losing what was typed, or show it
// twice. With toggle the request closes it instead (toggled, first).
func (s *Scheduler) again(j *Job) bool {
	same := func(x *Job) bool {
		return x != nil && x.req.Config == j.req.Config && x.req.Page == j.req.Page
	}
	// Or the one waiting to replace a busy dialog (waitToReplace).
	if !j.replaces() || !same(s.Cur) && !(len(s.queue) > 0 && s.queue[0].replaces() && same(s.queue[0])) {
		return false
	}
	j.finished = true
	j.Reply <- protocol.Response{Code: protocol.ExitCancelled, Version: protocol.Version}
	return true
}

// replace cancels the dialog on screen and the ones it covers, and shows j in
// the window they leave, which stays mapped. Waiting requests keep waiting;
// j goes before them. A toggle asked again closes instead (toggled, first).
func (s *Scheduler) replace(j *Job) {
	cancelled := protocol.Response{Code: protocol.ExitCancelled, Version: protocol.Version}
	covered, cur := s.stack, s.Cur
	s.stack = nil
	s.queue = append([]*Job{j}, s.queue...)
	for _, c := range covered {
		s.Complete(c, cancelled)
	}
	s.Complete(cur, cancelled) // and with nothing under it, the first waiting: j
}

// toggled handles a request for a config with toggle = true that is already
// showing or waiting (a keybind pressed again, or held down). Asking for the
// dialog that is on screen closes it, like a toggle key; asking for one that is
// already queued does nothing. Either way the repeat is answered as cancelled
// (status 1) and never queues, so mashing the key cannot pile up windows to
// close one by one. A --sub request is a deliberate nesting and is left alone.
func (s *Scheduler) toggled(j *Job) bool {
	if j.Cfg == nil || !j.Cfg.Toggle || j.req.Sub {
		return false
	}
	same := func(x *Job) bool {
		return x != nil && x != j && x.Cfg != nil && x.Cfg.Toggle && x.req.Config == j.req.Config
	}
	cancelled := protocol.Response{Code: protocol.ExitCancelled, Version: protocol.Version}
	if (same(s.Cur) || s.openedBy(s.Cur, same) || slices.ContainsFunc(s.stack, same)) && s.busy() {
		// The key pressed again while what it opened, or a dialog on top of
		// it, runs a command: closing now would stop it halfway. The press is
		// let go.
		j.finished = true
		j.Reply <- cancelled
		return true
	}
	switch {
	case same(s.Cur):
		j.finished = true
		j.Reply <- cancelled
		s.Complete(s.Cur, cancelled) // the key pressed again: close it
		return true
	case s.openedBy(s.Cur, same):
		j.finished = true
		j.Reply <- cancelled
		s.Complete(s.Cur, cancelled) // and with it what it was opened from
		return true
	case slices.ContainsFunc(s.stack, same):
		// Covered by a --sub dialog: it closes with what is on top of it.
		j.finished = true
		j.Reply <- cancelled
		at := slices.IndexFunc(s.stack, same)
		covered := s.stack[at:]
		s.stack = s.stack[:at]
		for _, c := range covered {
			s.Complete(c, cancelled)
		}
		s.Complete(s.Cur, cancelled)
		return true
	case slices.ContainsFunc(s.queue, same):
		j.finished = true
		j.Reply <- cancelled
		return true
	}
	return false
}

func (s *Scheduler) show(j *Job) {
	s.Cur = j
	s.P.Present(j)
}

// Complete ends j with r. It is safe to call for any job in any state and
// more than once.
func (s *Scheduler) Complete(j *Job, r protocol.Response) {
	if j.finished {
		return
	}
	j.finished = true
	j.Reply <- r
	s.P.Retire(j)
	if r.Code != protocol.ExitBack {
		s.endParents(j)
	}

	switch {
	case j != s.Cur: // a waiting or covered dialog ended early (client gone)
		covered := slices.Contains(s.stack, j)
		s.stack = slices.DeleteFunc(s.stack, func(x *Job) bool { return x == j })
		s.queue = slices.DeleteFunc(s.queue, func(x *Job) bool { return x == j })
		if covered {
			s.Ready() // a replacing request may have waited for its command
		}
	case len(s.stack) > 0:
		parent := s.stack[len(s.stack)-1]
		s.stack = s.stack[:len(s.stack)-1]
		s.Cur = parent
		s.P.Resume(parent)
		s.Ready() // a replacing request may have waited for what just closed
	case len(s.queue) > 0:
		next := s.queue[0]
		s.queue = s.queue[1:]
		s.show(next)
	default:
		s.Cur = nil
		s.idle(j, r)
	}
}

// idle runs when the last dialog has closed and nothing is waiting. A chain is
// only expected after an answer: if the dialog was cancelled the caller is
// done, so the window gets the ordinary short grace instead. Back always
// expects a follow-up (the dialog it returns to is being started), so it holds
// the window like --chain does.
func (s *Scheduler) idle(last *Job, r protocol.Response) {
	switch {
	case s.Oneshot || s.quitting:
		s.OnIdle()
	case last.req.Last && r.Code != protocol.ExitBack:
		s.P.Unmap()
	case last.req.Chain && r.Code == protocol.ExitSubmitted, r.Code == protocol.ExitBack:
		s.hold(s.Chain)
	default:
		s.P.Conceal()
		s.hold(s.Grace)
	}
}

// hold keeps the surface for ms, then releases it. Once the timer has fired
// its cancel function must not be used again: GLib may have handed the source
// id to something else by then.
func (s *Scheduler) hold(ms int) {
	s.cancelGrace = s.T.After(ms, func() {
		s.cancelGrace = nil
		s.P.Unmap()
	})
}

func (s *Scheduler) stopGrace() {
	if s.cancelGrace != nil {
		s.cancelGrace()
		s.cancelGrace = nil
	}
}

// DismissAll cancels the dialog on screen, everything under it and
// everything waiting, and releases the window at once, also when it was only
// being held open for a --chain that never came.
func (s *Scheduler) DismissAll() (showing bool) {
	cancelled := protocol.Response{Code: protocol.ExitCancelled, Version: protocol.Version}
	waiting := slices.Concat(s.queue, s.stack)
	showing = len(waiting) > 0 || s.Cur != nil
	s.queue, s.stack = nil, nil
	for _, j := range waiting {
		s.Complete(j, cancelled)
	}
	if s.Cur != nil {
		s.Complete(s.Cur, cancelled)
	}
	s.stopGrace()
	s.P.Unmap()
	return showing
}

// Quit leaves once the current work is done.
func (s *Scheduler) Quit() {
	s.quitting = true
	if s.Cur == nil {
		s.stopGrace()
		s.OnIdle()
	}
}

// openedBy reports whether one of those j was opened from matches.
func (s *Scheduler) openedBy(j *Job, match func(*Job) bool) bool {
	if j == nil {
		return false
	}
	for p := j.parent; p != nil; p = p.parent {
		if match(p) {
			return true
		}
	}
	return false
}
