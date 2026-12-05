// Package action is the one definition of spot's built-in actions (#36): narrow
// things the daemon does for a sandboxed mod that asks over its channel, or for
// a menu entry that names one. Both are checked here, by the same code (F1, F2).
//
// An action is a Spec: its name, the permission it needs, and its parameters,
// each typed and bounded. A request is checked against the Spec and the
// asker's grants before anything is done, and what is done is built from the
// checked values only: never a string joined into a command line, a shell, Lua
// or a compositor request (F2). There is no action that runs an arbitrary
// program, evaluates text or sends keys (F3); Register refuses a Spec that
// would.
//
// The kinds (hyprland.*, service, process, notify, clipboard, open, terminal,
// root) register themselves from packages of their own. This one does
// nothing. A root command (#37) is no arbitrary program either: it is the one
// listed in full in the approval, its holes filled with checked values.
package action

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Type is what a parameter's value is.
type Type int

const (
	Int    Type = iota + 1 // a whole number in [Min, Max]
	Number                 // a number in [Min, Max]
	Bool                   // true or false
	Choice                 // one of Choices
	Name                   // a thing named as the system said it (a monitor, a unit): plain characters only, NameMax long
	Text                   // one line of printable text, at most TextMax runes: only what is shown (a notification)
)

func (t Type) String() string {
	return [...]string{"?", "a whole number", "a number", "true or false", "one of a list", "a name", "a line of text"}[t]
}

// NameMax and TextMax bound a Name and a Text.
const (
	NameMax = 128
	TextMax = 1000
)

// Param is one parameter of an action.
type Param struct {
	Name     string
	Type     Type
	Min, Max float64  // Int, Number
	Choices  []string // Choice
	Optional bool
	// Len > 0: the value is a list of exactly Len values of Type, as gaps
	// in and out are [5, 10].
	Len int
	// Elems, when given, name and bound each value of such a list (Len of
	// them), each within Min and Max: gaps in is 0–50, out 0–100.
	Elems []Elem
	// Toggle: the value is a list of 2 to MaxToggle alternatives, each one
	// value as above; the action moves to the one after the one in effect.
	Toggle bool
	// Check, for a Text, says what else its value must be: nil when it is.
	Check func(string) error
	About string // a few words for the docs and the review
}

// Elem is one value of a list: its name, and its range.
type Elem struct {
	Name     string
	Min, Max float64
}

// MaxToggle is how many alternatives a toggle may have.
const MaxToggle = 8

// Spec is one action.
type Spec struct {
	Do    string // its full name: "hyprland.look.gaps"
	Kind  string // the permissions table that grants it: "hyprland"
	Grant string // the entry of that table that grants it: "look"; "" when Target names it
	// Target, when set, is the parameter whose value must itself be an entry
	// of the Kind's table: a service's unit, a process's name, a URL's host.
	Target string
	// Named, when set, is the name an entry of the Kind's table is asked
	// for by, where the entry is no plain name itself (a terminal's command
	// in full): Target names the one entry Named gives that name. "" names
	// nothing. Without it, Target is the entry.
	Named func(entry string) string
	// FoldTarget: the Target is a name of any case that means one thing (a
	// host): it is taken in small letters, and matches an entry of the
	// table whatever the entry's case.
	FoldTarget bool
	Params     []Param
	About      string
	// Dangerous: approving it is typed in full, and the review says why.
	Dangerous string
	// Read: it only reads, and returns what it read.
	Read bool
	// OneOf are groups of parameters of which exactly one is given: set or
	// toggle. Checked with the values, so that a config that gives neither
	// does not open, and a mod that does is refused as it asks.
	OneOf [][]string
	// Static is what else can be known of the values alone, before anything
	// is read or done: a unit's type, a temperature's gap. Its error is said
	// after the action's name.
	Static func(values map[string]any) error
	// More, when set, are the parameters the entry that granted it adds: the
	// holes of a root command (#37). Each is typed and bounded as any other;
	// an argument neither Params nor More names is refused. It needs Target.
	More func(entry string) ([]Param, error)
	// ModsOnly, when set, refuses it to a config, saying this: why a config
	// cannot name it.
	ModsOnly string
}

// Request is an action asked for: by a mod over its channel, or by a menu
// entry. Args are as decoded from JSON, TOML or Lua: numbers may be float64
// or int64, lists []any.
type Request struct {
	Do   string         `json:"do"`
	Args map[string]any `json:"args,omitempty"`
}

// Asker is who asks. A mod's grants are its approved permissions, by table
// and entry; a config, approved with its setup, needs none (F1 applies to
// mods: a config is yours). The zero Asker may do nothing.
type Asker struct {
	Config bool                         // a menu entry of a config the user opened
	Mod    string                       // the mod's name
	Parser bool                         // parsers can do no action (F7)
	Grants map[string]map[string]string // the mod's permissions: table, entry, reason
}

// Checked is a request that passed: its Spec and its values, each of the
// Go type its Param says (int64, float64, bool, string; []any of those for a
// list; [][]any or []any for a toggle).
type Checked struct {
	Spec   *Spec
	Values map[string]any
	Asker  Asker
	// Entry is the entry of the asker's table that granted it: the Grant,
	// or the one Target named. "" for a config, which needs none.
	Entry string
}

// Doer does a checked action. It builds what it does from c.Values only.
type Doer func(ctx context.Context, c Checked) (any, error)

var (
	mu    sync.RWMutex
	specs = map[string]*Spec{}
	doers = map[string]Doer{}
)

// forbidden are words no action may be named for, nor any parameter: what
// would run a program, evaluate text or send keys (F3).
var forbidden = []string{"exec", "eval", "dispatch", "keyword", "shell", "command", "cmd", "sendshortcut", "keys", "lua", "script"}

// Register adds an action. It panics on a Spec that is malformed or would
// break F3: it is called at start, from code, never from what is read.
func Register(s Spec, do Doer) {
	if err := s.valid(); err != nil {
		panic("action " + s.Do + ": " + err.Error())
	}
	mu.Lock()
	defer mu.Unlock()
	if _, dup := specs[s.Do]; dup {
		panic("action " + s.Do + ": registered twice")
	}
	specs[s.Do] = &s
	doers[s.Do] = do
}

func (s Spec) valid() error {
	if s.Do == "" || s.Kind == "" || !strings.HasPrefix(s.Do, s.Kind+".") {
		return errors.New("its name must start with its kind")
	}
	if (s.Grant == "") == (s.Target == "") {
		return errors.New("exactly one of Grant and Target")
	}
	for _, w := range strings.Split(s.Do, ".") {
		if slices.Contains(forbidden, strings.ToLower(w)) {
			return fmt.Errorf("%q may not be in an action's name (F3)", w)
		}
	}
	seen := map[string]bool{}
	target := false
	for _, p := range s.Params {
		if p.Name == "" || seen[p.Name] || slices.Contains(forbidden, strings.ToLower(p.Name)) {
			return fmt.Errorf("parameter %q", p.Name)
		}
		seen[p.Name] = true
		switch p.Type {
		case Int, Number:
			if !(p.Min <= p.Max) || math.IsInf(p.Min, 0) || math.IsInf(p.Max, 0) {
				return fmt.Errorf("parameter %s: no range", p.Name)
			}
		case Choice:
			if len(p.Choices) == 0 {
				return fmt.Errorf("parameter %s: no choices", p.Name)
			}
		case Bool, Name, Text:
		default:
			return fmt.Errorf("parameter %s: no type", p.Name)
		}
		if p.Name == s.Target {
			target = true
			if p.Type != Name || p.Len != 0 || p.Toggle || p.Optional {
				return fmt.Errorf("target %s must be one plain name", p.Name)
			}
		}
		if p.Check != nil && p.Type != Text {
			return fmt.Errorf("parameter %s: Check is for a Text", p.Name)
		}
		if p.Elems != nil {
			if len(p.Elems) != p.Len || p.Type != Int && p.Type != Number {
				return fmt.Errorf("parameter %s: Elems are the Len numbers of a list", p.Name)
			}
			for _, e := range p.Elems {
				if e.Name == "" || !(e.Min <= e.Max) || e.Min < p.Min || e.Max > p.Max {
					return fmt.Errorf("parameter %s: element %q", p.Name, e.Name)
				}
			}
		}
	}
	if s.Target != "" && !target {
		return fmt.Errorf("target %s is no parameter", s.Target)
	}
	if s.Named != nil && s.Target == "" || s.FoldTarget && (s.Target == "" || s.Named != nil) {
		return errors.New("Named and FoldTarget are of a target: it needs one, and only one of them")
	}
	for _, g := range s.OneOf {
		if len(g) < 2 {
			return errors.New("a OneOf group of fewer than two")
		}
		for _, n := range g {
			if !slices.ContainsFunc(s.Params, func(p Param) bool { return p.Name == n && p.Optional }) {
				return fmt.Errorf("OneOf: %s is no optional parameter", n)
			}
		}
	}
	if s.More != nil && s.Target == "" {
		return errors.New("More is of an entry: it needs a target")
	}
	return nil
}

// Lookup is the Spec of an action, nil when there is none.
func Lookup(do string) *Spec {
	mu.RLock()
	defer mu.RUnlock()
	return specs[do]
}

// All are the registered actions, by name.
func All() []*Spec {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]*Spec, 0, len(specs))
	for _, s := range specs {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Do < out[j].Do })
	return out
}

// Kinds are the permissions tables of the registered actions, and for each
// the entries that grant something: nil where the entries are targets.
func Kinds() map[string][]string {
	mu.RLock()
	defer mu.RUnlock()
	out := map[string][]string{}
	for _, s := range specs {
		if s.Grant != "" && !slices.Contains(out[s.Kind], s.Grant) {
			out[s.Kind] = append(out[s.Kind], s.Grant)
		} else if _, ok := out[s.Kind]; !ok {
			out[s.Kind] = nil
		}
	}
	return out
}

// Check is the one check of a request (F1, F2, F7): the action exists, the
// asker may do it, and every value is of its type and in its range. Nothing
// unknown passes: an argument no parameter names is refused.
func Check(req Request, from Asker) (Checked, error) {
	s := Lookup(req.Do)
	if s == nil {
		return Checked{}, fmt.Errorf("no action %q", visibleName(req.Do))
	}
	if from.Parser {
		return Checked{}, fmt.Errorf("%s: a parser can do no action", s.Do)
	}
	if from.Config && s.ModsOnly != "" {
		return Checked{}, fmt.Errorf("%s: %s", s.Do, s.ModsOnly)
	}
	named := func(params []Param) func(string) bool {
		return func(name string) bool {
			return slices.ContainsFunc(params, func(p Param) bool { return p.Name == name })
		}
	}
	for name := range req.Args {
		// The entry's own are known once it is: until then, only that one
		// of them is there.
		if !named(s.Params)(name) && s.More == nil {
			return Checked{}, fmt.Errorf("%s: no parameter %q", s.Do, visibleName(name))
		}
	}
	values := map[string]any{}
	if err := s.values(s.Params, req.Args, values); err != nil {
		return Checked{}, err
	}
	for _, g := range s.OneOf {
		n := 0
		for _, name := range g {
			if _, ok := values[name]; ok {
				n++
			}
		}
		if n != 1 {
			return Checked{}, fmt.Errorf("%s: give %s, one of them", s.Do, orList(g))
		}
	}
	if s.Static != nil {
		if err := s.Static(values); err != nil {
			return Checked{}, fmt.Errorf("%s: %w", s.Do, err)
		}
	}
	entry := ""
	if !from.Config {
		table := from.Grants[s.Kind]
		t, _ := values[s.Target].(string)
		switch {
		case s.Grant != "":
			if _, ok := table[s.Grant]; !ok {
				return Checked{}, fmt.Errorf("%s: mod %s has no permissions.%s %s", s.Do, from.Mod, s.Kind, s.Grant)
			}
			entry = s.Grant
		case s.Named != nil:
			var named []string
			for e := range table {
				if t != "" && s.Named(e) == t {
					named = append(named, e)
				}
			}
			if len(named) != 1 {
				return Checked{}, fmt.Errorf("%s: mod %s has %d permissions.%s entries named %q: one is needed", s.Do, from.Mod, len(named), s.Kind, t)
			}
			entry = named[0]
		case s.FoldTarget:
			var named []string
			for e := range table {
				if t != "" && strings.ToLower(e) == t {
					named = append(named, e)
				}
			}
			if len(named) == 0 {
				return Checked{}, fmt.Errorf("%s: mod %s has no permissions.%s %q", s.Do, from.Mod, s.Kind, t)
			}
			sort.Strings(named)
			entry = named[0]
		default:
			if _, ok := table[t]; !ok {
				return Checked{}, fmt.Errorf("%s: mod %s has no permissions.%s %q", s.Do, from.Mod, s.Kind, t)
			}
			entry = t
		}
	}
	all := s.Params
	if s.More != nil {
		if entry == "" {
			return Checked{}, fmt.Errorf("%s: no entry that grants it", s.Do)
		}
		more, err := s.More(entry)
		if err != nil {
			return Checked{}, fmt.Errorf("%s: %w", s.Do, err)
		}
		for _, p := range more {
			if named(s.Params)(p.Name) {
				return Checked{}, fmt.Errorf("%s: the entry's %s is one of its own parameters", s.Do, p.Name)
			}
		}
		if err := s.values(more, req.Args, values); err != nil {
			return Checked{}, err
		}
		all = append(slices.Clip(all), more...)
	}
	for name := range req.Args {
		if !named(all)(name) {
			return Checked{}, fmt.Errorf("%s: no parameter %q", s.Do, visibleName(name))
		}
	}
	return Checked{Spec: s, Values: values, Asker: from, Entry: entry}, nil
}

// values checks the arguments params name, putting each in out.
func (s *Spec) values(params []Param, args map[string]any, out map[string]any) error {
	for _, p := range params {
		raw, ok := args[p.Name]
		if !ok || raw == nil {
			if !p.Optional {
				return fmt.Errorf("%s: %s is needed", s.Do, p.Name)
			}
			continue
		}
		v, err := p.value(raw)
		if err != nil {
			return fmt.Errorf("%s: %s: %w", s.Do, p.Name, err)
		}
		if p.Name == s.Target && s.FoldTarget {
			v = strings.ToLower(v.(string))
		}
		out[p.Name] = v
	}
	return nil
}

// Do checks req and does it.
func Do(ctx context.Context, req Request, from Asker) (any, error) {
	c, err := Check(req, from)
	if err != nil {
		return nil, err
	}
	mu.RLock()
	do := doers[c.Spec.Do]
	mu.RUnlock()
	return do(ctx, c)
}

func (p Param) value(raw any) (any, error) {
	if p.Toggle {
		list, ok := raw.([]any)
		if !ok || len(list) < 2 || len(list) > MaxToggle {
			return nil, fmt.Errorf("a toggle is a list of 2 to %d alternatives", MaxToggle)
		}
		out := make([]any, len(list))
		for i, alt := range list {
			v, err := p.one(alt)
			if err != nil {
				return nil, fmt.Errorf("alternative %d: %w", i+1, err)
			}
			out[i] = v
		}
		return out, nil
	}
	return p.one(raw)
}

// one is a value, or a list of Len values.
func (p Param) one(raw any) (any, error) {
	if p.Len == 0 {
		return p.scalar(raw)
	}
	list, ok := raw.([]any)
	if !ok || len(list) != p.Len {
		return nil, fmt.Errorf("must be a list of %d", p.Len)
	}
	out := make([]any, len(list))
	for i, x := range list {
		q := p
		if p.Elems != nil {
			q.Min, q.Max = p.Elems[i].Min, p.Elems[i].Max
		}
		v, err := q.scalar(x)
		if err != nil {
			if p.Elems != nil {
				return nil, fmt.Errorf("%s %w", p.Elems[i].Name, err)
			}
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// orList is "a or b", "a, b or c".
func orList(names []string) string {
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

func (p Param) scalar(raw any) (any, error) {
	switch p.Type {
	case Int, Number:
		f, ok := number(raw)
		if !ok || math.IsNaN(f) {
			return nil, fmt.Errorf("must be %s", p.Type)
		}
		if f < p.Min || f > p.Max {
			return nil, fmt.Errorf("must be from %v to %v", p.Min, p.Max)
		}
		if p.Type == Int {
			if f != math.Trunc(f) {
				return nil, fmt.Errorf("must be %s", p.Type)
			}
			return int64(f), nil
		}
		return f, nil
	case Bool:
		b, ok := raw.(bool)
		if !ok {
			return nil, errors.New("must be true or false")
		}
		return b, nil
	case Choice:
		s, ok := raw.(string)
		if !ok || !slices.Contains(p.Choices, s) {
			return nil, fmt.Errorf("must be one of %s", strings.Join(p.Choices, ", "))
		}
		return s, nil
	case Name:
		s, ok := raw.(string)
		if !ok {
			return nil, errors.New("must be a name")
		}
		if err := NameError(s); err != nil {
			return nil, err
		}
		return s, nil
	case Text:
		s, ok := raw.(string)
		if !ok || !utf8.ValidString(s) || utf8.RuneCountInString(s) > TextMax || strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) && r != ' ' }) {
			return nil, fmt.Errorf("must be one line of printable text, at most %d long", TextMax)
		}
		if p.Check != nil {
			if err := p.Check(s); err != nil {
				return nil, err
			}
		}
		return s, nil
	}
	return nil, errors.New("of no type")
}

// PlainName is what a Name may be: as a monitor, unit, process, host or
// device is named, and nothing a shell, Lua or a compositor would read as
// more than a word.
func PlainName(s string) bool { return NameError(s) == nil }

// NameError is why s is no plain name, nil when it is one.
func NameError(s string) error {
	switch {
	case s == "":
		return errors.New("must be a name, not empty")
	case len(s) > NameMax:
		return fmt.Errorf("must be a name at most %d long, not %d", NameMax, len(s))
	case s[0] == '-':
		return errors.New("must be a name that does not start with -")
	}
	for _, r := range s {
		if !(r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || strings.ContainsRune("_.-@:", r)) {
			return errors.New("must be a plain name: letters, digits and _ . - @ : only")
		}
	}
	return nil
}

func number(raw any) (float64, bool) {
	switch v := raw.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), !(v > 1<<53 || v < -(1<<53))
	case int32:
		return float64(v), true
	}
	return 0, false
}

func visibleName(s string) string {
	if len(s) > 64 {
		s = s[:64] + "..."
	}
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}
