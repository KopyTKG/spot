// Package root is the built-in action root.run (#37): a command listed in full
// in a mod's [[permissions.root]], run as root through the user's escalator,
// after their password each time.
//
// The mod gives no command text. It names the entry, and a value for each of
// its holes; each value is checked against the hole's type (a port, a whole
// number, a plain name, one of a list) by internal/action before anything is
// done. spot builds the command's words itself, from the approved entry and
// those values, and hands them to the escalator as separate arguments, never as
// a shell line: `escalate <mod> <reason> -- <program> <words...>`. No value can
// become an option of the program: a name never starts with -, a number is
// never negative, and a value of a list is one the approval showed.
//
// The mod never has root and never sees the password: the escalator asks for
// it, at a terminal or, without one, in spot's password popup (spot-askpass),
// which hands it to sudo alone. The command runs on its own; the action
// returns once it has started. Every root command is in the mod's audit log:
// its words in full, and how it ended (F9).
package root

import (
	"context"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/mod"
)

func init() {
	action.Register(action.Spec{
		Do: "root.run", Kind: "root", Target: "name", Named: entryName, More: holes,
		Params: []action.Param{
			{Name: "name", Type: action.Name, About: "the name of an entry of [[permissions.root]]"},
		},
		Dangerous: "runs this command as root, after your password",
		About:     "run a command the approval lists in full as root, through your escalator, after your password each time",
		ModsOnly:  "it is for mods: a menu entry runs its command itself",
	}, run)
}

// Audit writes a line to a mod's audit log: kind and what, as the daemon
// keeps its events. The daemon sets it; unset, no root command runs, since it
// could not be recorded (F9).
var Audit func(mod, kind, what string)

// need is what needs the escalator, as its message says.
const need = "a root command of a mod"

// entryName is the name a request gives an entry: the name in its Key.
func entryName(key string) string {
	r, err := mod.ParseKey(key)
	if err != nil {
		return ""
	}
	return r.Name
}

// holes are the parameters an entry adds: one per hole, of its type.
func holes(key string) ([]action.Param, error) {
	r, err := mod.ParseKey(key)
	if err != nil {
		return nil, fmt.Errorf("the approved entry %q: %w", key, err)
	}
	var out []action.Param
	for _, h := range r.Holes {
		p := action.Param{Name: h.Name, About: "a hole of the command"}
		switch {
		case h.Choices != nil:
			p.Type, p.Choices = action.Choice, h.Choices
		case h.Type == mod.HolePort:
			p.Type, p.Min, p.Max = action.Int, 1, 65535
		case h.Type == mod.HoleInt:
			p.Type, p.Min, p.Max = action.Int, 0, mod.MaxHoleInt
		case h.Type == mod.HoleName:
			p.Type = action.Name
		default:
			return nil, fmt.Errorf("%s: of no type", h.Name)
		}
		out = append(out, p)
	}
	return out, nil
}

var holeRef = regexp.MustCompile(`\{([a-z][a-z0-9_]*)\}`)

// Argv is the command of r with its holes filled with values, as checked:
// int64 for a number, string for the rest. Each word stays one word: a value
// is put in as it is, and is not read again.
func Argv(r mod.Root, values map[string]any) ([]string, error) {
	var bad error
	out := make([]string, len(r.Command))
	for i, w := range r.Command {
		out[i] = holeRef.ReplaceAllStringFunc(w, func(ref string) string {
			name := ref[1 : len(ref)-1]
			v, err := value(r, name, values[name])
			if err != nil && bad == nil {
				bad = fmt.Errorf("%s: %w", name, err)
			}
			return v
		})
	}
	if bad != nil {
		return nil, bad
	}
	return out, nil
}

// value is one hole's value as a word, checked again by the hole's type: no
// value may become an option of the program.
func value(r mod.Root, name string, raw any) (string, error) {
	i := slices.IndexFunc(r.Holes, func(h mod.Hole) bool { return h.Name == name })
	switch {
	case i < 0:
		return "", errors.New("of no type")
	case raw == nil:
		return "", errors.New("no value")
	}
	h := r.Holes[i]
	switch {
	case h.Choices != nil:
		// One of the values the approval showed, as it showed it.
		if v, ok := raw.(string); ok && slices.Contains(h.Choices, v) {
			return v, nil
		}
		return "", fmt.Errorf("must be one of %s", strings.Join(h.Choices, ", "))
	case h.Type == mod.HolePort || h.Type == mod.HoleInt:
		v, ok := raw.(int64)
		switch {
		case !ok:
			return "", errors.New("must be a whole number")
		case v < 0:
			return "", errors.New("a negative number could be read as an option")
		case h.Type == mod.HolePort && (v < 1 || v > 65535):
			return "", errors.New("must be a port, 1 to 65535")
		case v > mod.MaxHoleInt:
			return "", fmt.Errorf("must be at most %d", mod.MaxHoleInt)
		}
		return strconv.FormatInt(v, 10), nil
	case h.Type == mod.HoleName:
		v, ok := raw.(string)
		switch {
		case !ok:
			return "", errors.New("must be a name")
		case strings.HasPrefix(v, "-"):
			return "", errors.New("a value starting with - could be read as an option")
		case !action.PlainName(v):
			return "", fmt.Errorf("%q is no plain name", v)
		case strings.Trim(v, ".") == "":
			return "", fmt.Errorf("%q would name a folder, not a thing", v)
		}
		return v, nil
	}
	return "", errors.New("of no type")
}

// busy is held while a root command runs: one password popup at a time.
var busy sync.Mutex

func run(_ context.Context, c action.Checked) (any, error) {
	if c.Asker.Config || c.Entry == "" {
		return nil, errors.New("root.run is for mods: a menu entry runs its command itself")
	}
	if Audit == nil {
		return nil, errors.New("root.run: no audit log to record it in: refused")
	}
	r, err := mod.ParseKey(c.Entry)
	if err != nil {
		return nil, fmt.Errorf("root.run: the approved entry: %w", err)
	}
	argv, err := Argv(r, c.Values)
	if err != nil {
		return nil, fmt.Errorf("root.run %s: %w", r.Name, err)
	}
	notRun := func(err error) (any, error) {
		Audit(c.Asker.Mod, "root", fmt.Sprintf("not run: %s: %v", strings.Join(argv, " "), err))
		return nil, fmt.Errorf("root.run %s: %w", r.Name, err)
	}
	// What runs as root is root's own: else anything running as you could
	// change it between your password and its start.
	prog, err := filepath.EvalSymlinks(argv[0])
	if err != nil {
		return notRun(fmt.Errorf("there is no program %s", argv[0]))
	}
	if err := escalate.By.Program(prog); err != nil {
		return notRun(fmt.Errorf("the program is not root's alone: %w", err))
	}
	argv[0] = prog
	if !busy.TryLock() {
		return notRun(errors.New("another root command is waiting for your password, or still running"))
	}
	reason := c.Asker.Grants["root"][c.Entry]
	cmd, err := escalate.Command(need, c.Asker.Mod, reason, argv...)
	if err != nil {
		busy.Unlock()
		return notRun(err)
	}
	// No terminal: the escalator asks in a popup. Nothing of the command's
	// output goes to the mod; what it says on failure, to the daemon's log.
	var said bounded
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = "/", nil, nil, &said
	if err := cmd.Start(); err != nil {
		busy.Unlock()
		return notRun(err)
	}
	line := strings.Join(argv, " ")
	Audit(c.Asker.Mod, "root", "started: "+line)
	go func() {
		defer busy.Unlock()
		err := cmd.Wait()
		status := cmd.ProcessState.ExitCode()
		switch {
		case err == nil:
			Audit(c.Asker.Mod, "root", "ended, status 0: "+line)
		case status >= 0:
			Audit(c.Asker.Mod, "root", fmt.Sprintf("ended, status %d (refused, a wrong password, or the command failed): %s", status, line))
			if len(said.b) > 0 {
				log.Printf("mod %s: root %s: %s", c.Asker.Mod, r.Name, strconv.Quote(string(said.b)))
			}
		default:
			Audit(c.Asker.Mod, "root", fmt.Sprintf("ended: %v: %s", err, line))
		}
	}()
	return nil, nil
}

// bounded keeps the last part of what is written to it.
type bounded struct{ b []byte }

const maxSaid = 2 << 10

func (w *bounded) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	if len(w.b) > maxSaid {
		w.b = w.b[len(w.b)-maxSaid:]
	}
	return len(p), nil
}
