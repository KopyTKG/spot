// Package wrap is the one definition of the wrappers whose own words spot
// follows to the program they start (#65): uwsm-app, setsid, systemd-run, env
// and xdg-terminal-exec. Approval (internal/commands) and the check before a
// command (internal/shell) both take the program from here, so that they
// cannot disagree on it.
//
// A wrapper counts only by its bare name, unquoted, as the line's first word.
// Its own words must be plain: letters, digits and _ - . / + , : @ % =,
// separated by spaces or tabs; anything a shell would quote, expand or split
// otherwise makes the line not checked, as does an option not listed here. It
// never guesses where the program is.
//
// Not wrappers: sh -c, bash -c, exec, nohup, timeout, sudo, doas, pkexec,
// flatpak and any other. What they start is a string, or depends on more than
// their words.
//
// Standard library only, and nothing that starts a program: the writer links it.
package wrap

import "strings"

// MaxDepth is how many wrappers deep a program is followed.
const MaxDepth = 3

// option is one option of a wrapper, as its parser takes it.
type option struct {
	short byte   // 0: none
	long  string // "": none
	value bool   // takes a value: -u x, -ux, --unit=x, --unit x
	ok    func(v string) bool
}

// grammar is what one wrapper takes before its program.
type grammar struct {
	options  []option
	dashdash bool // "--" ends the options
	needDash bool // the program comes only after "--"
	// assign: NAME=value words follow the options (env).
	assign bool
	// done says whether what was seen lets the program be followed.
	done func(seen map[string]bool) bool
	// program refuses a program word the wrapper takes for something else.
	program func(raw string, seen map[string]bool) bool
}

// The wrappers, each option as `<name> --help` and its man page say on Arch
// (uwsm 0.27, util-linux 2.42, systemd 262, coreutils 9.12,
// xdg-terminal-exec 0.14).
var known = map[string]*grammar{
	// uwsm-app hands its words to `uwsm app` (argparse), which starts them
	// through systemd-run in the caller's shell. -T (a terminal) and -h are
	// not followed. A Desktop Entry (x.desktop, x.desktop:action) is no
	// program.
	"uwsm-app": {
		options: []option{
			{short: 's', value: true}, {short: 't', value: true, ok: oneOf("scope", "service")},
			{short: 'a', value: true}, {short: 'u', value: true}, {short: 'd', value: true},
			{short: 'p', value: true, ok: property}, {short: 'S', value: true, ok: oneOf("out", "err", "both")},
		},
		dashdash: true, needDash: true,
		program: func(raw string, _ map[string]bool) bool { return !strings.Contains(raw, ".desktop") },
	},
	"setsid": {
		options: []option{
			{short: 'f', long: "fork"}, {short: 'w', long: "wait"}, {short: 'c', long: "ctty"},
		},
		dashdash: true,
	},
	// Only a user's own unit: no other user, host, machine or root folder.
	"systemd-run": {
		options: []option{
			{long: "user"}, {long: "scope"}, {short: 'q', long: "quiet"}, {short: 'G', long: "collect"},
			{short: 'd', long: "same-dir"},
			{short: 'u', long: "unit", value: true}, {short: 'p', long: "property", value: true, ok: property},
			{long: "description", value: true}, {long: "slice", value: true},
			{short: 'E', long: "setenv", value: true, ok: setenv},
		},
		dashdash: true,
		done:     func(seen map[string]bool) bool { return seen["user"] },
	},
	// env -i takes PATH away: the program is then found only by its path.
	"env": {
		options: []option{{short: 'i', long: "ignore-environment"}},
		assign:  true,
		program: func(raw string, seen map[string]bool) bool {
			return !seen["ignore-environment"] || strings.Contains(raw, "/")
		},
	},
	// Any other dashed word is an option of the terminal's, and dropped.
	"xdg-terminal-exec": {dashdash: true},
}

// Unwrap follows line through the wrappers it starts with. at is where the
// program's own words begin in line; wrappers are where each wrapper's name
// is. A line that starts with no wrapper is its own program: no wrappers, at
// 0; so is a wrapper's name with nothing after it, which wraps nothing
// (xdg-terminal-exec alone starts a terminal). ok is false where a wrapper's
// words are not ones listed here, or name no program; wrappers then holds
// those found.
func Unwrap(line string) (wrappers []int, at int, ok bool) {
	i := skip(line, 0)
	for {
		name, end := token(line, i)
		g := grammarOf(name)
		if g == nil || skip(line, end) == len(line) {
			if len(wrappers) == 0 {
				return nil, 0, true
			}
			return wrappers, i, true
		}
		if len(wrappers) == MaxDepth {
			return wrappers, -1, false
		}
		wrappers = append(wrappers, i)
		next, good := g.parse(line, end)
		if !good {
			return wrappers, -1, false
		}
		i = next
	}
}

func grammarOf(name string) *grammar { return known[name] }

// parse reads a wrapper's words from i, and is where its program begins.
func (g *grammar) parse(line string, i int) (int, bool) {
	seen := map[string]bool{}
	ended := false
	var w string
	for {
		i = skip(line, i)
		w, _ = token(line, i)
		if !plain(w) {
			// Its program, quoted or expanded, if its options are done;
			// checked below.
			break
		}
		if w == "--" && g.dashdash {
			i = skip(line, i+len(w))
			ended = true
			break
		}
		if !strings.HasPrefix(w, "-") || w == "-" || w == "--" {
			break
		}
		n, good := g.option(line, i, seen)
		if !good {
			return 0, false
		}
		i = n
	}
	if g.needDash && !ended {
		return 0, false
	}
	if g.assign {
		for {
			w, _ = token(line, i)
			name, _, is := strings.Cut(w, "=")
			if !is || !plain(w) {
				break
			}
			if !identifier(name) || name == "PATH" {
				return 0, false
			}
			i = skip(line, i+len(w))
		}
	}
	if g.done != nil && !g.done(seen) {
		return 0, false
	}
	// The program's word as written: an option or an assignment once its
	// quotes are gone is none, nor is one the wrapper looks for elsewhere.
	raw, _ := token(line, i)
	if raw == "" || strings.HasPrefix(strings.TrimLeft(raw, `"'`), "-") || strings.Contains(raw, "=") || relative(raw) {
		return 0, false
	}
	if g.program != nil && !g.program(raw, seen) {
		return 0, false
	}
	return i, true
}

// option reads the option at i and its value: getopt's way, stopping at the
// first word that is none. Every value must be a plain word, and not one that
// looks like an option.
func (g *grammar) option(line string, i int, seen map[string]bool) (int, bool) {
	w, end := token(line, i)
	value := func(o option, v string, attached bool) (int, bool) {
		if !attached {
			v, end = token(line, skip(line, end))
			if v == "" || !plain(v) || strings.HasPrefix(v, "-") {
				return 0, false
			}
		}
		if o.ok != nil && !o.ok(v) {
			return 0, false
		}
		return end, true
	}
	if long, ok := strings.CutPrefix(w, "--"); ok {
		name, v, attached := strings.Cut(long, "=")
		o, found := g.find(0, name)
		switch {
		case !found, !o.value && attached, o.value && attached && v == "":
			return 0, false
		}
		seen[name] = true
		if o.value {
			return value(o, v, attached)
		}
		return end, true
	}
	for j := 1; j < len(w); j++ {
		o, found := g.find(w[j], "")
		if !found {
			return 0, false
		}
		seen[key(o)] = true
		if o.value {
			return value(o, w[j+1:], j+1 < len(w))
		}
	}
	return end, true
}

func (g *grammar) find(short byte, long string) (option, bool) {
	for _, o := range g.options {
		if short != 0 && o.short == short || long != "" && o.long == long {
			return o, true
		}
	}
	return option{}, false
}

func key(o option) string {
	if o.long != "" {
		return o.long
	}
	return string(o.short)
}

// skip is i past spaces and tabs.
func skip(line string, i int) int {
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return i
}

// token is the word at i, up to a space, a tab or the end, and its end.
func token(line string, i int) (string, int) {
	end := i
	for end < len(line) && line[end] != ' ' && line[end] != '\t' {
		end++
	}
	return line[i:end], end
}

// plain is a word a shell takes as it is written.
func plain(w string) bool {
	if w == "" {
		return false
	}
	for _, r := range w {
		if !(r < 0x80 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') || strings.ContainsRune("_-./+,:@%=", r)) {
			return false
		}
	}
	return true
}

// relative is a program named by a path from the folder it is started in:
// behind a wrapper that may be another folder.
func relative(raw string) bool {
	if !strings.Contains(raw, "/") {
		return false
	}
	for _, p := range []string{"/", "~/", "$", `"/`, `"$`, "'/"} {
		if strings.HasPrefix(raw, p) {
			return false
		}
	}
	return true
}

func identifier(s string) bool {
	for i, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}

func oneOf(vs ...string) func(string) bool {
	return func(v string) bool {
		for _, x := range vs {
			if v == x {
				return true
			}
		}
		return false
	}
}

// properties are the unit properties that do not change which file a path
// names, nor how the program is looked for: no root folder, mount, search
// path or environment.
var properties = map[string]bool{
	"Type": true, "ExitType": true, "CollectMode": true, "StandardOutput": true, "StandardError": true,
	"KillMode": true, "KillSignal": true, "TimeoutStopSec": true, "SendSIGHUP": true, "Description": true,
	"CPUWeight": true, "CPUQuota": true, "IOWeight": true, "MemoryHigh": true, "MemoryMax": true, "TasksMax": true, "Nice": true,
}

func property(v string) bool {
	name, _, ok := strings.Cut(v, "=")
	return ok && properties[name]
}

// setenv is NAME or NAME=value, not PATH.
func setenv(v string) bool {
	name, _, _ := strings.Cut(v, "=")
	return identifier(name) && name != "PATH"
}
