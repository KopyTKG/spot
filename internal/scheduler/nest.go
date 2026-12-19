package scheduler

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// A menu entry or a tile with dialog = "other.toml" opens that config in the
// same window, with no second process. Back returns to where one was; any other
// end of it ends both, as when the entry had run `spot other.toml` and closed.

// ErrOwnProcess: the dialog asks for a password, which is only ever typed into
// the process of whoever opens it (see config.HasPassword), it is a window and
// what opens it is not, or it has a backend, which lives as long as its process.
var ErrOwnProcess = errors.New("this dialog is shown by a process of its own")

// OpenedPath is the file dialog = "name" means: beside the config that says it,
// or under the caller's home.
func OpenedPath(from, name string, env []string) string {
	if rest, ok := strings.CutPrefix(name, "~/"); ok {
		if home, ok := protocol.EnvLookup(env)("HOME"); ok {
			return filepath.Join(home, rest)
		}
	}
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(filepath.Dir(from), name)
}

// ChildRequest is what opening name from parent asks for. It is made on the main
// loop; Child may then build it elsewhere.
func ChildRequest(parent *Job, name string) protocol.Request {
	req := parent.req
	req.Config = OpenedPath(parent.Config, name, parent.Env)
	req.Page, req.Stdin, req.Own = "", "", false
	req.Chain, req.Last, req.Sub, req.Replace, req.Back = false, false, false, false, true
	// What the parent was told about its own look and values is not the child's.
	req.Env = slices.DeleteFunc(slices.Clone(parent.Env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return name == "SPOT_BACK" || name == "SPOT_TITLE" || name == "SPOT_FOOTER" || name == "SPOT_PLACEHOLDER" ||
			name == "SPOT_QUERY" || name == "SPOT_LABEL" || strings.HasPrefix(name, "SPOT_DEFAULT") ||
			strings.HasPrefix(name, "SPOT_CURRENT_") || strings.HasPrefix(name, "SPOT_VALUE")
	})
	return req
}

// Child builds the dialog, with the same checks as when it is asked for by name.
func Child(req protocol.Request, mods config.ModSource) (*Job, error) {
	j, err := BuildJob(req, mods)
	if errors.Is(err, ErrOwnProcess) || errors.Is(err, config.ErrPasswordWindow) && req.Window { // opened from a window
		return nil, ErrOwnProcess
	}
	if err != nil {
		tellRefused(err)
		return nil, err
	}
	if j.Cfg.HasPassword() || j.Cfg.Window && !req.Window {
		return nil, ErrOwnProcess
	}
	return j, nil
}

// Nest shows child in place of parent, if parent is still what is on screen.
func (s *Scheduler) Nest(parent, child *Job) bool {
	if s.Cur != parent || parent.finished || len(s.queue)+len(s.stack) >= maxWaiting {
		return false
	}
	child.parent, child.over = parent, parent
	s.stopGrace()
	s.P.Suspend(parent)
	s.stack = append(s.stack, parent)
	s.show(child)
	return true
}

// endParents finishes those a child was opened from, when it ends other than by
// Back: they were only waiting to be returned to.
func (s *Scheduler) endParents(j *Job) {
	for p := j.parent; p != nil && !p.finished; p = p.parent {
		p.finished = true
		p.Reply <- protocol.Response{Code: protocol.ExitSubmitted, Version: protocol.Version}
		s.stack = slices.DeleteFunc(s.stack, func(x *Job) bool { return x == p })
		s.P.Retire(p)
	}
}
