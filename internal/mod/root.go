package mod

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// RootEntry is one [[permissions.root]] of mod.toml (#37): a command that
// runs as root, through the user's escalator, after their password each time.
//
//	[[permissions.root]]
//	name    = "delete"
//	command = ["/usr/bin/ufw", "delete", "allow", "{port}/{proto}"]
//	port    = "port"
//	proto   = ["tcp", "udp"]
//	reason  = "delete a rule"
//
// Its keys are name, command and reason, output (#67: true hands what the
// command prints to the mod), and one per hole: a type ("port", "int",
// "name", "ip", "ports") or a list of the values allowed. It is kept as read,
// so that what the approval record holds is what mod.toml said; Root reads it.
type RootEntry map[string]any

// Hole types, as mod.toml names them.
const (
	HolePort  = "port"  // a whole number from 1 to 65535
	HoleInt   = "int"   // a whole number from 0 to MaxHoleInt: never one that starts with -
	HoleName  = "name"  // a plain name (letters, digits, _ . - @ :), not starting with - or @, not only dots
	HoleIP    = "ip"    // an IPv4 or IPv6 address, or a network (address/prefix length): IPValue
	HolePorts = "ports" // a port, a range a:b, or a list of them split by commas: PortsValue
)

// holeTypes are the types a hole may be given, as mod.toml names them.
var holeTypes = []string{HolePort, HoleInt, HoleName, HoleIP, HolePorts}

// typeList is holeTypes as the errors say them.
const typeList = `"port", "int", "name", "ip" or "ports"`

// MaxHoleInt is the largest "int".
const MaxHoleInt = 1<<31 - 1

// Limits of one entry: a command is short, and is read in full at approval.
const (
	maxRoot        = 32
	maxRootWords   = 24
	maxRootWord    = 128
	maxRootHoles   = 8
	maxRootChoices = 16
	maxRootChoice  = 64
	maxRootReason  = 200
)

// Root is an entry as spot reads it.
type Root struct {
	Name    string
	Command []string // the program first, a full path; holes as {name} within words
	Reason  string
	Holes   []Hole // by name
	// Output: what the command prints is kept for the mod, which reads it
	// with root.output (#67).
	Output bool
}

// Hole is a typed value of a command.
type Hole struct {
	Name    string
	Type    string   // HolePort, HoleInt, HoleName, HoleIP, HolePorts; "" with Choices
	Choices []string // the values allowed, when it is one of a list
}

var (
	rootName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	holeName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	holeRef  = regexp.MustCompile(`\{([^{}]*)\}`)
)

// rootKeys are the keys of an entry that are no hole.
var rootKeys = []string{"name", "command", "reason", "output"}

// outputMark ends the Key of an entry whose output the mod is handed.
const outputMark = "(output to the mod)"

// plainWord is what a word of a command, or a value of a list, may hold:
// printable ASCII and no space. What is shown at approval and in the popup is
// then what the program gets, letter for letter: no look-alike letters, no
// invisible ones.
func plainWord(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] > '~' {
			return false
		}
	}
	return s != ""
}

// Root reads the entry, or says what is wrong with it.
func (e RootEntry) Root() (Root, error) {
	var r Root
	name, ok := e["name"].(string)
	if !ok || !rootName.MatchString(name) {
		return r, errors.New(`name: say which command this is, as a mod asks for it: small letters, digits, - and _, starting with a letter ("delete")`)
	}
	r.Name = name
	fail := func(format string, a ...any) (Root, error) {
		return Root{}, fmt.Errorf("%s: "+format, append([]any{name}, a...)...)
	}
	reason, _ := e["reason"].(string)
	if strings.TrimSpace(reason) == "" {
		return fail("needs the reason for it")
	}
	// It is shown with the command in the password popup: it may not push
	// the command out of sight, nor be read differently there.
	if len(reason) > maxRootReason || !plainReason(reason) {
		return fail("reason: one line of printable ASCII, at most %d long, words split by single spaces", maxRootReason)
	}
	r.Reason = reason
	if o, there := e["output"]; there {
		b, ok := o.(bool)
		if !ok {
			return fail("output: true or false: true hands what the command prints to the mod")
		}
		r.Output = b
	}
	words, ok := strings_(e["command"])
	switch {
	case !ok || len(words) == 0:
		return fail(`command: a list of words, the program first: ["/usr/bin/ufw", "delete", "allow", "{port}/{proto}"]`)
	case len(words) > maxRootWords:
		return fail("command: more than %d words", maxRootWords)
	}
	used := map[string]bool{}
	for i, w := range words {
		if len(w) > maxRootWord || !plainWord(w) {
			return fail("command: word %d: printable ASCII without spaces, at most %d long: each word is one argument, and no shell reads it", i+1, maxRootWord)
		}
		rest := holeRef.ReplaceAllStringFunc(w, func(ref string) string {
			used[ref[1:len(ref)-1]] = true
			return ""
		})
		if strings.ContainsAny(rest, "{}") {
			return fail("command: word %d: { and } are only for holes, as {port}", i+1)
		}
		if i == 0 && rest != w {
			return fail("command: the program is written out, never a hole")
		}
	}
	prog := words[0]
	if !filepath.IsAbs(prog) || filepath.Clean(prog) != prog {
		return fail("command: the program is a full, plain path (/usr/bin/ufw): nothing is looked for on PATH")
	}
	r.Command = words
	for k, v := range e {
		if slices.Contains(rootKeys, k) {
			continue
		}
		if !holeName.MatchString(k) {
			return fail("%q: a hole is named with small letters, digits and _, starting with a letter", k)
		}
		if !used[k] {
			return fail("%s: no word of the command has {%s}", k, k)
		}
		h := Hole{Name: k}
		switch t := v.(type) {
		case string:
			if !slices.Contains(holeTypes, t) {
				return fail(`%s: the type is `+typeList+`, or a list of the values allowed`, k)
			}
			h.Type = t
		default:
			list, ok := strings_(v)
			if !ok || len(list) == 0 || len(list) > maxRootChoices {
				return fail(`%s: the type is `+typeList+`, or a list of 1 to %d values allowed`, k, maxRootChoices)
			}
			for _, c := range list {
				if len(c) > maxRootChoice || !plainWord(c) || strings.ContainsAny(c, "{}[]|;()") {
					return fail("%s: %q: a value is printable ASCII, at most %d long, without spaces, { } [ ] | ; ( or )", k, c, maxRootChoice)
				}
				if slices.Contains(h.Choices, c) {
					return fail("%s: %q twice", k, c)
				}
				h.Choices = append(h.Choices, c)
			}
		}
		r.Holes = append(r.Holes, h)
	}
	for k := range used {
		if slices.Contains(rootKeys, k) || !slices.ContainsFunc(r.Holes, func(h Hole) bool { return h.Name == k }) {
			return fail("command: {%s} is used, and not given a type: %s = "+typeList+" or a list", k, k)
		}
	}
	if len(r.Holes) > maxRootHoles {
		return fail("more than %d holes", maxRootHoles)
	}
	slices.SortFunc(r.Holes, func(a, b Hole) int { return strings.Compare(a.Name, b.Name) })
	return r, nil
}

// plainReason is a reason as the popup shows it: printable ASCII, words split
// by single spaces, none at either end.
func plainReason(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' || s[i] > '~' {
			return false
		}
	}
	return s == strings.TrimSpace(s) && !strings.Contains(s, "  ")
}

// strings_ is v as a list of strings, as TOML or JSON decoded it.
func strings_(v any) ([]string, bool) {
	switch l := v.(type) {
	case []string:
		return l, true
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			s, ok := x.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// rootEntries reads every entry, refusing two of one name.
func rootEntries(entries []RootEntry) ([]Root, error) {
	if len(entries) > maxRoot {
		return nil, fmt.Errorf("permissions.root: more than %d commands", maxRoot)
	}
	var out []Root
	for i, e := range entries {
		r, err := e.Root()
		if err != nil {
			return nil, fmt.Errorf("permissions.root %d: %w", i+1, err)
		}
		if slices.ContainsFunc(out, func(o Root) bool { return o.Name == r.Name }) {
			return nil, fmt.Errorf("permissions.root: two commands are named %s", r.Name)
		}
		out = append(out, r)
	}
	return out, nil
}

// Key is the entry in one line: its name, its command, its holes, and
// whether its output is handed to the mod. It is how the entry is granted,
// so that any change to the command, or to output, is a change of what was
// approved:
//
//	delete: /usr/bin/ufw delete allow {port}/{proto}  (port: port; proto: [tcp|udp])
//	sockets: /usr/bin/ss -H -tunap  (output to the mod)
//
// No word holds a space, so the two spaces end the command. ParseKey reads it
// back.
func (r Root) Key() string {
	s := r.Name + ": " + strings.Join(r.Command, " ")
	if len(r.Holes) > 0 {
		s += "  (" + r.holes() + ")"
	}
	if r.Output {
		s += "  " + outputMark
	}
	return s
}

// holes are the holes as Key writes them.
func (r Root) holes() string {
	var holes []string
	for _, h := range r.Holes {
		t := h.Type
		if t == "" {
			t = "[" + strings.Join(h.Choices, "|") + "]"
		}
		holes = append(holes, h.Name+": "+t)
	}
	return strings.Join(holes, "; ")
}

// ParseKey reads what Key wrote, and checks it as mod.toml is checked.
func ParseKey(key string) (Root, error) {
	name, rest, ok := strings.Cut(key, ": ")
	if !ok {
		return Root{}, errors.New("not a root command")
	}
	e := RootEntry{"name": name, "reason": "-"}
	if r, ok := strings.CutSuffix(rest, "  "+outputMark); ok {
		rest, e["output"] = r, true
	}
	command, holes, _ := strings.Cut(rest, "  ")
	e["command"] = toAny(strings.Split(command, " "))
	if holes != "" {
		inner, ok := strings.CutPrefix(holes, "(")
		if inner, ok = strings.CutSuffix(inner, ")"); !ok {
			return Root{}, errors.New("not a root command")
		}
		for _, h := range strings.Split(inner, "; ") {
			n, t, ok := strings.Cut(h, ": ")
			if !ok || n == "" {
				return Root{}, errors.New("not a root command")
			}
			if _, dup := e[n]; dup {
				return Root{}, fmt.Errorf("%s twice", n)
			}
			if list, ok := strings.CutPrefix(t, "["); ok {
				list, _ = strings.CutSuffix(list, "]")
				e[n] = toAny(strings.Split(list, "|"))
			} else {
				e[n] = t
			}
		}
	}
	r, err := e.Root()
	if err != nil {
		return Root{}, err
	}
	if r.Key() != key {
		return Root{}, errors.New("not a root command as spot writes one")
	}
	r.Reason = ""
	return r, nil
}

func toAny(s []string) []any {
	out := make([]any, len(s))
	for i, x := range s {
		out[i] = x
	}
	return out
}
