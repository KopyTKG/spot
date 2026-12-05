package scheduler

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/notify"
	"gitlab.com/KopyTKG/spot/internal/setupcheck"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// maxStyle is the largest stylesheet read.
const maxStyle = 4 << 20

// Setups is where the approvals of setups are: root's, for whoever runs spot,
// found from no environment variable or file of theirs (F12, F20). A variable
// so that a test build can point it elsewhere.
var Setups = func() approval.Store {
	return approval.Store{Records: filepath.Join(approval.RecordsRoot, strconv.Itoa(os.Getuid()))}
}

// checkSetup holds the files read to open the config at path against the
// approval of its setup: setup.toml, the config, what it includes and its
// stylesheet, on the bytes that were parsed. What it gives checks each command
// of the config before it starts; nil for a config in no setup.
func checkSetup(path string, data []byte, cfg *config.Config, css, style string) (shell.Check, error) {
	c, err := setupcheck.Open(Setups(), path)
	if err != nil || c == nil {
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
	if style != "" {
		if err := c.File(css, setupcheck.Sum([]byte(style))); err != nil {
			return nil, err
		}
	}
	return &setupCheck{c: c, told: map[string]bool{}}, nil
}

// setupCheck is the check of one opened config's commands. Each refusal is
// said once by a notification: a source runs on every key.
type setupCheck struct {
	c    *setupcheck.Check
	mu   sync.Mutex
	told map[string]bool
}

func (s *setupCheck) Command(line string, env []string, dir string) error {
	err := s.c.Command(line, env, dir)
	if err == nil {
		return nil
	}
	s.mu.Lock()
	first := !s.told[line]
	s.told[line] = true
	s.mu.Unlock()
	if first {
		log.Printf("not run: %v", err)
		go notify.Send(config.Daemon().Notify, "spot: a command was not run", err.Error())
	}
	return err
}

// tellRefused says by a notification that a dialog opened from another did
// not open because of its setup; one asked for by name is said by the client.
func tellRefused(err error) {
	var r *setupcheck.Refused
	if errors.As(err, &r) {
		go notify.Send(config.Daemon().Notify, "spot: a dialog did not open", err.Error())
	}
}
