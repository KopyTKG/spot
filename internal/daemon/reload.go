package daemon

// A widget that is up follows its files (#98): when its config, a file that
// includes, its stylesheet or spot.css changes, and the new ones would open, the
// process runs itself again with them. Until they would, it stays as it is.
// The daemon follows the widgets list of daemon.toml the same way.

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"log"
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/placement"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/scheduler"
)

const (
	filesEvery = 500 * time.Millisecond
	// A change that was refused is tried again also with no file changed: it
	// may have been approved since.
	refusedEvery = 3 * time.Second
	listEvery    = time.Second
	// How many looks in a row find no config before the widget ends: an editor
	// may move a file away and write it anew.
	goneAfter = 6
)

var errNotWidget = errors.New("it is no widget any more: turn it off")

// stamp is what the files hold now.
func stamp(files []string, placed string) [sha256.Size]byte {
	h := sha256.New()
	h.Write([]byte(placed))
	for _, f := range files {
		data, err := config.ReadFile(f)
		sum := sha256.Sum256(data)
		h.Write(sum[:])
		if err != nil {
			h.Write([]byte{1})
		}
	}
	return [sha256.Size]byte(h.Sum(nil))
}

type follower struct {
	loaded, seen [sha256.Size]byte
	refused      string // why, of the change that waits; "" when none does
	tried        time.Time
	check        func() error
}

// look is given what the files hold now and reports whether to load them. It
// waits for two readings alike, as an editor writes a file in steps.
func (f *follower) look(now [sha256.Size]byte, at time.Time) bool {
	settled := now == f.seen
	f.seen = now
	switch {
	case !settled:
		return false
	case now == f.loaded && f.refused == "":
		return false
	case f.refused != "" && at.Sub(f.tried) < refusedEvery:
		return false
	}
	f.tried = at
	if err := f.check(); err != nil {
		if said := err.Error(); said != f.refused {
			f.refused = said
			log.Printf("widget: a change is waiting, what is up stays: %v", err)
		}
		return false
	}
	return true
}

// followFiles calls reload once the widget's files changed to ones that open,
// or it was placed elsewhere (#105). placed is what the user had said of it when
// it opened.
// The function it returns stops it.
func followFiles(req protocol.Request, cfg *config.Config, css, placed string, reload, gone func()) (stop func()) {
	reloads := true
	for _, it := range cfg.Items {
		if it.Type == "list" && it.Stdin { // what was piped in cannot be read again
			log.Print("widget: its rows are from stdin: it does not reload")
			reloads = false
		}
	}
	files := append([]string{req.Config, css, config.BaseStyle()}, cfg.Files...)
	files = slices.DeleteFunc(files, func(f string) bool { return f == "" })
	f := &follower{check: func() error {
		next, err := scheduler.Check(req)
		if err == nil && !next.Widget() {
			err = errNotWidget
		}
		return err
	}}
	f.loaded = stamp(files, placed)
	f.seen = f.loaded
	quit := make(chan struct{})
	go func() {
		tick := time.NewTicker(filesEvery)
		defer tick.Stop()
		missing := 0
		for {
			select {
			case <-quit:
				return
			case at := <-tick.C:
				if _, err := os.Stat(req.Config); errors.Is(err, fs.ErrNotExist) {
					missing++
				} else {
					missing = 0
				}
				if missing == goneAfter {
					log.Printf("widget: %s is gone: closing", req.Config)
					gone()
					return
				}
				if missing == 0 && reloads && f.look(stamp(files, placement.Of(req.Config).String()), at) {
					reload()
					return
				}
			}
		}
	}()
	return func() { close(quit) }
}

// again runs this process anew, with what it was started with. It returns only
// when it could not.
func again(env ...string) {
	self, err := os.Executable()
	if err == nil {
		_, err = os.Stat(self)
	}
	if err != nil { // replaced by an upgrade: the one that runs
		self = "/proc/self/exe"
	}
	log.Printf("widget: reload: %v", syscall.Exec(self, os.Args, append(os.Environ(), env...)))
}

// followList puts up the widgets added to daemon.toml and takes down those
// removed from it.
func followList(had []string) {
	for range time.Tick(listEvery) {
		now, err := config.DaemonWidgets()
		if err != nil {
			continue // half written, or broken: what is up stays
		}
		added, removed := listChange(had, now)
		for _, name := range removed {
			CloseWindow(config.ResolveConfigPath(name))
		}
		startWidgets(added)
		had = now
	}
}

func listChange(had, now []string) (added, removed []string) {
	for _, name := range now {
		if !slices.Contains(had, name) {
			added = append(added, name)
		}
	}
	for _, name := range had {
		if !slices.Contains(now, name) {
			removed = append(removed, name)
		}
	}
	return added, removed
}
