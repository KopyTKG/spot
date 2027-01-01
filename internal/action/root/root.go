// Package root is the built-in action root.run (#37): a command listed in full
// in a mod's [[permissions.root]], run as root through the user's escalator,
// after their password each time.
//
// The mod gives no command text. It names the entry, and a value for each of
// its holes; each value is checked against the hole's type (a port, a whole
// number, a plain name, an IP address or network, ports, one of a list) by
// internal/action before anything is done, and again as the words are built.
// spot builds the command's words itself, from the approved entry and those
// values, and hands them to the escalator as separate arguments, never as a
// shell line: `escalate <mod> <reason> -- <program> <words...>`. No value can
// become an option of the program: a name never starts with -, a number is
// never negative, an address or ports are digits, letters a to f, . : / and ,
// alone, and a value of a list is one the approval showed.
//
// The mod never has root and never sees the password: the escalator asks for
// it, at a terminal or, without one, in spot's password popup (spot-askpass),
// which hands it to sudo alone. The command runs on its own; the action
// returns its id once it has started, and when it ends the mod's request
// root_ended is called with that id and how it ended. Every root command is in
// the mod's audit log: its words in full, and how it ended (F9). It is killed,
// with its process group, after Limit.
//
// No word may name a file in a folder an approved mod may write (as the #36
// actions refuse), nor may the program be anything but root's alone.
//
// Nothing the command prints reaches the mod, unless its entry says output =
// true (#67): then what it writes to its output, text, at most MaxOutput of
// it, is kept once it has ended, until the mod reads it with root.output and
// the id, or for Keep. What it writes to its error output never reaches the
// mod.
package root

import (
	"bytes"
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
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/KopyTKG/spot/internal/action"
	"github.com/KopyTKG/spot/internal/action/system"
	"github.com/KopyTKG/spot/internal/escalate"
	"github.com/KopyTKG/spot/internal/mod"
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
	action.Register(action.Spec{
		Do: "root.output", Kind: "root", Target: "name", Named: entryName, Read: true,
		Params: []action.Param{
			{Name: "name", Type: action.Name, About: "the name of an entry of [[permissions.root]] that says output = true"},
			{Name: "id", Type: action.Int, Min: 1, Max: 1 << 53, About: "the id root.run returned"},
		},
		Dangerous: "hands the mod what a command printed as root",
		About:     "what a root command whose entry says output = true printed, once it has ended: text, cut and whether it was cut; read once",
		ModsOnly:  "it is for mods: a menu entry runs its command itself",
	}, output)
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
		case h.Type == mod.HoleIP || h.Type == mod.HolePorts:
			t := h.Type
			p.Type, p.Check = action.Text, func(s string) error {
				_, err := mod.HoleValue(t, s)
				return err
			}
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
		case strings.HasPrefix(v, "@"):
			// Some programs read @file as arguments taken from a file.
			return "", errors.New("a value starting with @ could be read as a file of arguments")
		case !action.PlainName(v):
			return "", fmt.Errorf("%q is no plain name", v)
		case strings.Trim(v, ".") == "":
			return "", fmt.Errorf("%q would name a folder, not a thing", v)
		}
		return v, nil
	case h.Type == mod.HoleIP || h.Type == mod.HolePorts:
		// Its canonical text: an address or network as netip writes it,
		// ports as given, or refused.
		v, ok := raw.(string)
		if !ok {
			return "", errors.New("must be text")
		}
		return mod.HoleValue(h.Type, v)
	}
	return "", errors.New("of no type")
}

// busy is held while a root command runs: one password popup at a time.
var busy sync.Mutex

// Limits of one root command. Variables for the tests alone.
var (
	// Limit is the most a root command may take, from its start, the
	// password popup included: then the escalator's process group is
	// killed.
	Limit = 5 * time.Minute
	// waitDelay is how long its output is waited for once it has ended: a
	// program it left behind may hold it open.
	waitDelay = 5 * time.Second
	// Keep is how long the output of a command that has ended is kept for
	// its mod to read.
	Keep = 5 * time.Minute
)

// MaxOutput is the most of a command's output kept for its mod: past it,
// the output is cut at its last whole line within it.
const MaxOutput = 1 << 20

// maxKept is how many outputs of one mod are kept at once: past it, the
// oldest goes.
const maxKept = 8

// Ended tells the mod how its root command ended (the request root_ended):
// its id as root.run returned it, the entry's name, its exit status (-1 when
// it was killed) and how it ended. The daemon sets it; unset, nobody is told.
var Ended func(mod string, e End)

// End is how a root command ended.
type End struct {
	ID     int64
	Name   string // the entry's
	Status int    // the escalator's exit status; -1 when killed
	How    string // "ended", "timeout" (killed at Limit), "killed"
}

// OK is whether it ended with status 0.
func (e End) OK() bool { return e.How == "ended" && e.Status == 0 }

// Args are e as the mod's request root_ended gets them: id, name, status,
// "true" or "false", how.
func (e End) Args() []string {
	return []string{strconv.FormatInt(e.ID, 10), e.Name, strconv.Itoa(e.Status), strconv.FormatBool(e.OK()), e.How}
}

var ids atomic.Int64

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
	// A mod does not start the writer of approvals: it records what it is told
	// for whoever types the password (#101).
	if filepath.Base(prog) == "spot-approve" {
		return notRun(errors.New("spot-approve approves: a mod does not run it"))
	}
	// Nor may any file a word names lie where a mod may write (#36's rule).
	if err := system.Planted(c.Asker, argv); err != nil {
		return notRun(err)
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
	// output goes to the mod, unless its entry says output = true; what it
	// says on failure goes to the daemon's log, never to the mod.
	// A group of its own, to be killed whole at Limit; and killed if the
	// daemon dies first (the escalator script, not sudo: a set-uid program
	// drops the parent-death signal when it starts).
	var said bounded
	var printed *first
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = "/", nil, nil, &said
	if r.Output {
		printed = &first{max: MaxOutput}
		cmd.Stdout = printed
	}
	cmd.WaitDelay = waitDelay
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err := cmd.Start(); err != nil {
		busy.Unlock()
		return notRun(err)
	}
	id := ids.Add(1)
	line := strings.Join(argv, " ")
	Audit(c.Asker.Mod, "root", fmt.Sprintf("started (%d): %s", id, line))
	if printed != nil {
		keep(c.Asker.Mod, id, &kept{name: r.Name, running: true})
	}
	var timedOut atomic.Bool
	timer := time.AfterFunc(Limit, func() {
		timedOut.Store(true)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})
	// Who is told is fixed when it starts, not read again when it ends.
	audit, ended := Audit, Ended
	go func() {
		err := cmd.Wait()
		timer.Stop()
		e := End{ID: id, Name: r.Name, Status: -1, How: "killed"}
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Exited() {
			e.Status, e.How = ws.ExitStatus(), "ended"
		}
		var k *kept
		if printed != nil {
			k = printed.kept(r.Name)
			keep(c.Asker.Mod, id, k)
		}
		switch {
		case timedOut.Load():
			e.Status, e.How = -1, "timeout"
			audit(c.Asker.Mod, "root", fmt.Sprintf("ended (%d): took too long, killed after %v: %s", id, Limit, line))
		case e.How == "killed":
			audit(c.Asker.Mod, "root", fmt.Sprintf("ended (%d): %v: %s", id, err, line))
		case e.Status == 0:
			audit(c.Asker.Mod, "root", fmt.Sprintf("ended (%d), status 0: %s", id, line))
		default:
			audit(c.Asker.Mod, "root", fmt.Sprintf("ended (%d), status %d (refused, a wrong password, or the command failed): %s", id, e.Status, line))
		}
		if k != nil {
			audit(c.Asker.Mod, "root", fmt.Sprintf("output (%d): %s", id, k.said()))
		}
		if e.Status != 0 && len(said.b) > 0 {
			log.Printf("mod %s: root %s: %s", c.Asker.Mod, r.Name, strconv.Quote(string(said.b)))
		}
		busy.Unlock()
		if ended != nil {
			ended(c.Asker.Mod, e)
		}
	}()
	return id, nil
}

// first keeps the first max bytes written to it, and notes that there were
// more.
type first struct {
	b    []byte
	max  int
	over bool
}

func (w *first) Write(p []byte) (int, error) {
	n := len(p)
	if room := w.max - len(w.b); n > room {
		w.over = true
		p = p[:max(room, 0)]
	}
	w.b = append(w.b, p...)
	return n, nil
}

// kept is what a command printed, as its mod reads it.
type kept struct {
	name    string // the entry's
	running bool
	text    string
	cut     bool
	err     error // why there is no text
	until   time.Time
}

// kept is what w holds, made text: cut at the last whole line within max
// when there was more, refused when it is no text.
func (w *first) kept(name string) *kept {
	b := w.b
	if w.over {
		if i := bytes.LastIndexByte(b, '\n'); i >= 0 {
			b = b[:i+1]
		} else {
			// A line longer than all of it: at its last whole character.
			for n := 0; n < utf8.UTFMax && len(b) > 0 && !utf8.Valid(b); n++ {
				b = b[:len(b)-1]
			}
		}
	}
	k := &kept{name: name, text: string(b), cut: w.over}
	if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		k.text, k.err = "", errors.New("what it printed is not text: it is not handed to the mod")
	}
	return k
}

// said is how much was kept, for the audit log.
func (k *kept) said() string {
	switch {
	case k.err != nil:
		return "not text, not kept"
	case k.cut:
		return fmt.Sprintf("%d bytes, cut at %d, kept for the mod", len(k.text), MaxOutput)
	}
	return fmt.Sprintf("%d bytes, kept for the mod", len(k.text))
}

var (
	keptMu sync.Mutex
	// outputs are what commands printed, by mod and id.
	outputs = map[string]map[int64]*kept{}
)

// keep keeps k for mod's command id, for Keep once it is no longer running;
// what has been kept longer goes, and the oldest past maxKept.
func keep(mod string, id int64, k *kept) {
	keptMu.Lock()
	defer keptMu.Unlock()
	k.until = time.Now().Add(Keep)
	m := outputs[mod]
	if m == nil {
		m = map[int64]*kept{}
		outputs[mod] = m
	}
	m[id] = k
	sweep()
	for len(m) > maxKept {
		oldest := int64(-1)
		for i := range m {
			if oldest < 0 || i < oldest {
				oldest = i
			}
		}
		delete(m, oldest)
	}
}

// output is root.output: what the command printed, read once.
func output(_ context.Context, c action.Checked) (any, error) {
	if c.Asker.Config || c.Entry == "" {
		return nil, errors.New("root.output is for mods")
	}
	r, err := mod.ParseKey(c.Entry)
	if err != nil {
		return nil, fmt.Errorf("root.output: the approved entry: %w", err)
	}
	if !r.Output {
		return nil, fmt.Errorf("root.output: the entry %s does not say output = true: what it prints is not kept", r.Name)
	}
	id := c.Values["id"].(int64)
	keptMu.Lock()
	defer keptMu.Unlock()
	sweep()
	k, ok := outputs[c.Asker.Mod][id]
	if !ok || k.name != r.Name || !k.running && time.Now().After(k.until) {
		return nil, fmt.Errorf("root.output %s: no output of command %d: not one of this entry's, read already, or kept no longer (%v)", r.Name, id, Keep)
	}
	if k.running {
		return nil, fmt.Errorf("root.output %s: command %d is still running: read its output once root_ended says it ended", r.Name, id)
	}
	delete(outputs[c.Asker.Mod], id)
	if k.err != nil {
		return nil, fmt.Errorf("root.output %s: command %d: %w", r.Name, id, k.err)
	}
	return map[string]any{"text": k.text, "cut": k.cut}, nil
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

// sweep drops what has been kept past Keep, of every mod, so that it is not
// held until the same mod runs another command. keptMu is held.
func sweep() {
	now := time.Now()
	for mod, m := range outputs {
		for i, o := range m {
			if !o.running && now.After(o.until) {
				delete(m, i)
			}
		}
		if len(m) == 0 {
			delete(outputs, mod)
		}
	}
}

// Forget drops every output kept for mod: when it is reloaded, changed or
// revoked, nothing its earlier commands printed is left for a mod of that name.
func Forget(mod string) {
	keptMu.Lock()
	defer keptMu.Unlock()
	delete(outputs, mod)
}
