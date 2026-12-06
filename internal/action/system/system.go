// Package system is the built-in actions that reach the desktop rather than
// Hyprland (#36, #67): service, process, notify, clipboard, open, terminal,
// audio and brightness. Each
// registers itself with internal/action, which checks every request; what is
// done here is built from the checked values only.
//
// No action here runs a program a request chooses (F3): every program is a
// constant, found in /usr/bin and nowhere else, and given its arguments as
// separate words, never through a shell. The one place a program starts is
// command below. terminal runs the command the mod's approval lists in full,
// and only once the files it names are ones no approved mod can write.
package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modperm"
	"gitlab.com/KopyTKG/spot/internal/sandbox"
)

// binDir is where the programs below are: never the caller's PATH. Tests
// put fakes elsewhere.
var binDir = sandbox.SystemPath

// The programs these actions start, and no others.
const (
	systemctl      = "systemctl"
	systemdAnalyze = "systemd-analyze"
	busctl         = "busctl"
	wlCopy         = "wl-copy"
	wlPaste        = "wl-paste"
	xdgOpen        = "xdg-open"
	terminalStart  = "xdg-terminal-exec"
	makoctl        = "makoctl"
	pwDump         = "pw-dump"
	wpctl          = "wpctl"
	uwsmApp        = "uwsm-app"
	gio            = "gio"
)

// waitDelay is how long what a program left behind may hold its output once
// it has exited or been stopped: a child that keeps the pipe open must not
// stretch an action past its time.
const waitDelay = 300 * time.Millisecond

// command is the one program an action starts: name is one of the constants
// above, args the checked values, each a word of its own. It runs in a
// process group of its own, and when ctx ends the whole group is killed, not
// only the program: what it started goes with it.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, filepath.Join(binDir, name), args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
	c.WaitDelay = waitDelay
	return c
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

// Writable is set by the daemon: every folder that any approved mod may
// write, its [permissions.write] expanded as modperm.Expand does (full,
// clean paths). Not the asking mod's alone: mod B could plant what mod A's
// action runs, or what a menu entry's does. Unset, an action that starts
// something outside the sandbox is refused, a config's too.
//
// These checks are defence in depth, not the line: a mod that may write where
// something runs later is out of its sandbox anyway, and the approval review
// says so of such a grant. They refuse what can be seen to be planted.
var Writable func() ([]string, error)

// Getenv is what paths in permissions mean, as the sandbox reads them: the
// daemon sets the approval store's. The folders programs read their
// configuration from are taken from both it and the daemon's environment.
var Getenv = os.Getenv

// both are the variables paths may name, as the approvals and as the
// daemon's environment say: what a started program reads is in one or the
// other.
func both() []map[string]string {
	return []map[string]string{modperm.Vars(Getenv), modperm.Vars(os.Getenv)}
}

// writable are the folders mods may write: all that Writable says, and the
// asker's own, each as named and with its links followed. A grant that cannot
// be resolved is an error: what it covers cannot be told.
func writable(a action.Asker) ([]string, error) {
	var all []string
	switch {
	case Writable != nil:
		w, err := Writable()
		if err != nil {
			return nil, fmt.Errorf("what mods may write cannot be told: %w", err)
		}
		all = append(all, w...)
	default:
		return nil, errors.New("what approved mods may write cannot be told, so what this would run cannot be checked: refused")
	}
	vars := modperm.Vars(Getenv)
	for asked := range a.Grants["write"] {
		p, err := modperm.Expand(asked, vars)
		if err != nil {
			return nil, fmt.Errorf("mod %s: write %w", a.Mod, err)
		}
		all = append(all, p)
	}
	var out []string
	for _, p := range all {
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("a mod may write %q, which is not a full path", p)
		}
		out = append(out, filepath.Clean(p))
		if r := resolved(p); r != filepath.Clean(p) {
			out = append(out, r)
		}
	}
	return out, nil
}

// resolved is path with the links of the longest part of it that is there
// followed: a file not made yet lies where its folder's links lead, and a
// link to a file not made yet where it points.
func resolved(path string) string { return resolve(path, 40) }

func resolve(path string, hops int) string {
	path = filepath.Clean(path)
	rest := ""
	for p := path; ; p = filepath.Dir(p) {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		// A link whose target is not there yet: where it would be.
		if st, err := os.Lstat(p); err == nil && st.Mode()&os.ModeSymlink != 0 && hops > 0 {
			if to, err := os.Readlink(p); err == nil {
				if !filepath.IsAbs(to) {
					to = filepath.Join(filepath.Dir(p), to)
				}
				return resolve(filepath.Join(to, rest), hops-1)
			}
		}
		if p == filepath.Dir(p) {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

// within is whether path is dir or below it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// notWritable refuses a file a mod could change: in or below a folder one
// may write, as named or once its links are followed. what says what the
// file is, for the error.
func notWritable(folders []string, what, path string) error {
	for _, p := range []string{filepath.Clean(path), resolved(path)} {
		for _, dir := range folders {
			if within(p, dir) {
				return fmt.Errorf("%s %s is in %s, which a mod may write: it could change what runs", what, path, dir)
			}
		}
	}
	return nil
}

// notReached refuses a folder a mod could write in, or above which it may
// write: what lies in it decides what runs.
func notReached(folders []string, what, dir string) error {
	if err := notWritable(folders, what, dir); err != nil {
		return err
	}
	for _, d := range []string{filepath.Clean(dir), resolved(dir)} {
		for _, w := range folders {
			if within(w, d) {
				return fmt.Errorf("%s %s holds %s, which a mod may write: it could change what runs", what, dir, w)
			}
		}
	}
	return nil
}

// pathsIn are the files a word of a command line may name: itself, what
// follows an = (a list split at : and ,), and what follows an option's
// letters (-I/x). abs are full paths; rel are paths relative to where the
// command runs. A URL is neither.
func pathsIn(word string) (abs, rel []string) {
	parts := []string{word}
	if _, v, ok := strings.Cut(word, "="); ok && strings.Contains(v, "://") {
		parts = append(parts, v)
	} else if ok {
		parts = append(parts, strings.FieldsFunc(v, func(r rune) bool { return r == ':' || r == ',' })...)
	}
	for n, p := range parts {
		switch i := strings.IndexByte(p, '/'); {
		case i < 0 || strings.Contains(p, "://"):
		case i == 0:
			abs = append(abs, p)
		case p[0] == '-' && strings.Trim(p[:i], "-ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz") == "":
			abs = append(abs, p[i:]) // -I/x
		case n == 0 && len(parts) > 1:
			// key=value: the value is one of the parts
		default:
			rel = append(rel, p)
		}
	}
	return abs, rel
}

// Planted refuses the words of a command, as root.run (#37) builds them, when
// one names a file (pathsIn; a bare word as a file in /, where it runs) in a
// folder any approved mod may write, as named or once its links are followed:
// what runs as root, or what it reads, could have been put there. When what
// mods may write cannot be told, everything is refused.
func Planted(a action.Asker, words []string) error {
	folders, err := writable(a)
	if err != nil {
		return err
	}
	for _, w := range words {
		abs, _ := pathsIn(w)
		if !strings.ContainsRune(w, '/') {
			abs = append(abs, filepath.Join("/", w))
		}
		for _, p := range abs {
			if err := notWritable(folders, "the file", p); err != nil {
				return err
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
