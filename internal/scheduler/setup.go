package scheduler

import (
	"errors"
	"log"
	"sync"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/notify"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// maxStyle is the largest stylesheet read.
const maxStyle = 4 << 20

// checkSetup holds the files read to open the config at path against the
// approvals of the setups they lie in: the config, what it includes and its
// stylesheets, on the bytes that were parsed. What it gives checks each command
// of the config before it starts, wherever the config is: the program a
// command names may lie in a setup when the config does not (F13).
func checkSetup(path string, data []byte, cfg *config.Config, styles map[string]string) (shell.Check, error) {
	c, err := setupcheck.Open(setupcheck.Store(), path)
	if err != nil {
		return nil, err
	}
	if err := c.File(path, setupcheck.Sum(data)); err != nil {
		return nil, err
	}
	for _, f := range cfg.Files {
		if err := c.File(f, cfg.Digests[f]); err != nil {
			return nil, err
		}
	}
	for css, style := range styles {
		if style != "" {
			if err := c.File(css, setupcheck.Sum([]byte(style))); err != nil {
				return nil, err
			}
		}
	}
	// A dialog of a setup in editing mode says so, and until when (#58).
	if until, on := c.Editing(path); on {
		cfg.Editing = setupcheck.EditingLine(until)
	}
	return &setupCheck{c: c, told: map[string]bool{}}, nil
}

// maxTold is how many refusals of one dialog are each said: past it, they
// are only logged.
const maxTold = 32

// setupCheck is the check of one opened config's commands. Each refusal is
// said once by a notification: a source runs on every key, each time with
// another line, and is refused for the same reason.
type setupCheck struct {
	c    *setupcheck.Check
	mu   sync.Mutex
	told map[string]bool // by what was refused and why
}

func (s *setupCheck) Command(line string, env []string, dir string) error {
	err := s.c.Command(line, env, dir)
	if err == nil {
		return nil
	}
	why := err.Error()
	on := refusedSetup(err)
	s.mu.Lock()
	first := !s.told[why] && len(s.told) < maxTold
	if first {
		s.told[why] = true
	}
	s.mu.Unlock()
	log.Printf("not run: %v", err)
	if first {
		go notify.Review(notify.Daemon(), "spot: a command was not run", why, on...)
	}
	return err
}

// refusedSetup is what spot manage is to show of err: the setup that refused.
func refusedSetup(err error) []string {
	var r *setupcheck.Refused
	if errors.As(err, &r) && r.Folder != "" {
		return []string{"setup", r.Folder}
	}
	return nil
}

// tellRefused says by a notification that a dialog opened from another did
// not open because of its setup; one asked for by name is said by the client.
func tellRefused(err error) {
	var r *setupcheck.Refused
	if errors.As(err, &r) {
		go notify.Review(notify.Daemon(), "spot: a dialog did not open", err.Error(), refusedSetup(err)...)
	}
}
