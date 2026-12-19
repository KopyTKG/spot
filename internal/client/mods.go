package client

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// Mods reaches mods through the daemon, for a dialog that is not shown by it.
type Mods struct{}

func ask(req protocol.Request) (protocol.Response, error) {
	req.Version = protocol.Version
	r, ok := ViaDaemon(req)
	switch {
	case !ok:
		return r, errors.New("mods run in the daemon, and it could not be reached")
	case r.Code != 0:
		return r, errors.New(strings.TrimPrefix(strings.TrimSpace(r.Stderr), "spot: "))
	}
	return r, nil
}

// Get is a value of a mod.
func (Mods) Get(full string) (json.RawMessage, string, error) {
	r, err := ask(protocol.Request{Op: protocol.OpGet, Name: full})
	return r.Result, strings.TrimPrefix(strings.TrimSpace(r.Stderr), "spot: "), err
}

// Call runs a request of a mod.
func (Mods) Call(full string, args []string) error {
	_, err := ask(protocol.Request{Op: protocol.OpCall, Name: full, Args: args})
	return err
}

// Ask makes a request and returns what it answered.
func (Mods) Ask(full string, args []string) (json.RawMessage, error) {
	r, err := ask(protocol.Request{Op: protocol.OpCall, Name: full, Args: args})
	return r.Result, err
}

// watchAgain is how long to wait before looking for a daemon that ended.
var watchAgain = 2 * time.Second

// Watch follows a value until stop, for a window that is left open. A daemon
// that ends is said as a value nobody can tell; it is not started again for
// this alone, as whoever stopped it wants it stopped, but followed once it runs.
func (Mods) Watch(full string) (<-chan config.ModUpdate, func(), error) {
	out, quit := make(chan config.ModUpdate, 1), make(chan struct{})
	give := func(u config.ModUpdate) {
		select { // one not read yet is replaced
		case <-out:
		default:
		}
		out <- u
	}
	refused := errors.New("refused")
	req := protocol.Request{Op: protocol.OpWatch, Version: protocol.Version, Name: full}
	go func() {
		for start := true; ; {
			stale, err := watch(req, start, quit, func(r protocol.Response) error {
				said := strings.TrimPrefix(strings.TrimSpace(r.Stderr), "spot: ")
				if r.Code != 0 {
					give(config.ModUpdate{Err: said})
				} else {
					give(config.ModUpdate{Result: r.Result, Warning: said})
				}
				if r.Code == protocol.ExitUsage { // asking again would not help
					return refused
				}
				return nil
			})
			select {
			case <-quit:
				return
			default:
			}
			switch {
			case errors.Is(err, refused):
				return
			case stale && outdated():
				give(config.ModUpdate{Err: "spot was updated: open this again"})
				return
			case !stale: // else the old one was stopped, and the next is ours
				give(config.ModUpdate{Err: "the daemon, which runs the mods, is not running"})
			}
			start = stale
			select {
			case <-quit:
				return
			case <-time.After(watchAgain):
			}
		}
	}()
	var once sync.Once
	return out, func() { once.Do(func() { close(quit) }) }, nil
}

// Parse runs a parser.
func (Mods) Parse(parser string, input []byte) (json.RawMessage, error) {
	r, err := ask(protocol.Request{Op: protocol.OpParse, Name: parser, Stdin: string(input)})
	return r.Result, err
}
