// Package system is the built-in actions that reach the desktop rather than
// Hyprland (#36): service, process, notify, clipboard, open and terminal. Each
// registers itself with internal/action, which checks every request; what is
// done here is built from the checked values only.
//
// No action here runs a program a request chooses (F3): every program is a
// constant, found in /usr/bin and nowhere else, and given its arguments as
// separate words, never through a shell. The one place a program starts is
// command below. terminal runs the command the mod's approval lists in full,
// and only once the files it names are ones the mod cannot write.
package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modperm"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
)

// binDir is where the programs below are: never the caller's PATH. Tests
// put fakes elsewhere.
var binDir = sandbox.SystemPath

// The programs these actions start, and no others.
const (
	systemctl     = "systemctl"
	wlCopy        = "wl-copy"
	wlPaste       = "wl-paste"
	xdgOpen       = "xdg-open"
	terminalStart = "xdg-terminal-exec"
)

// command is the one program an action starts: name is one of the constants
// above, args the checked values, each a word of its own.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, filepath.Join(binDir, name), args...)
}

// notInstalled says which package a missing program comes from.
func notInstalled(err error, name, pkg string) error {
	if missing(err) {
		return fmt.Errorf("%s is not installed (package %s)", filepath.Join(binDir, name), pkg)
	}
	return err
}

// missing is whether err is a program that is not there.
func missing(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist)
}

// who is the asker as a notification names it.
func who(a action.Asker) string {
	if a.Config || a.Mod == "" {
		return "spot"
	}
	return a.Mod
}

// writable are the folders the asker may write, as its approval names them,
// resolved as the sandbox resolves them: a config, none. A grant that cannot
// be resolved is an error: what it covers cannot be told.
func writable(a action.Asker) ([]string, error) {
	if a.Config {
		return nil, nil
	}
	vars := modperm.Vars(os.Getenv)
	var out []string
	for asked := range a.Grants["write"] {
		p, err := modperm.Expand(asked, vars)
		if err != nil {
			return nil, fmt.Errorf("mod %s: write %w", a.Mod, err)
		}
		out = append(out, p)
		if r, err := filepath.EvalSymlinks(p); err == nil && r != p {
			out = append(out, r)
		}
	}
	return out, nil
}

// within is whether path is dir or below it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// notWritable refuses a file the asker could change: in or below a folder it
// may write, as named or once its links are followed. what says what the
// file is, for the error.
func notWritable(a action.Asker, folders []string, what, path string) error {
	paths := []string{filepath.Clean(path)}
	if r, err := filepath.EvalSymlinks(path); err == nil {
		paths = append(paths, r)
	}
	for _, p := range paths {
		for _, dir := range folders {
			if within(p, dir) {
				return fmt.Errorf("%s %s is in %s, which mod %s may write: it could change what runs", what, path, dir, a.Mod)
			}
		}
	}
	return nil
}

// bounded keeps the first max bytes written to it and notes that there were
// more.
type bounded struct {
	b    []byte
	max  int
	over bool
}

func (w *bounded) Write(p []byte) (int, error) {
	n := len(p)
	if room := w.max - len(w.b); n > room {
		w.over = true
		p = p[:max(room, 0)]
	}
	w.b = append(w.b, p...)
	return n, nil
}
