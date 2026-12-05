// Package commands finds every command a config runs, and says of each whether
// a setup's approval covers what it starts (#57). It reads; it runs nothing.
//
// Which keys hold commands is marked on the config's own structs with
// `spot:"command"`, so that a new key cannot be forgotten here.
package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/wrap"
)

// Command is one command of a config, and where it is written.
type Command struct {
	File  string // the config, by its path inside the setup
	Where string // the key, as written: "page.main.entry[2].exec"
	Line  string
}

// Action is one built-in action a config names (#36), and where: a key
// marked `spot:"action"`, a table of do and its arguments. It is not a
// command: it starts no program, and what it may do is spot's own, checked
// when the config opens and again when it is done. Approving a setup approves
// what its menus do, so the review lists these too, apart.
type Action struct {
	File  string // the config, by its path inside the setup
	Where string // the key, as written: "page.main.entry[2].action"
	Do    string // its name: "hyprland.look.gaps"
	Args  string // its arguments, as TOML writes them: "toggle = [[5, 10], [0, 0]]"
}

// In is every command in v, a config as read, in the order of its keys.
func In(v any) []Command {
	var f found
	walk(reflect.ValueOf(v), "", &f)
	return f.commands
}

type found struct {
	commands []Command
	actions  []Action
}

func key(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
	if name == "" {
		return strings.ToLower(f.Name)
	}
	return name
}

func join(at, k string) string {
	if at == "" {
		return k
	}
	return at + "." + k
}

func walk(v reflect.Value, at string, out *found) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			walk(v.Elem(), at, out)
		}
	case reflect.Struct:
		t := v.Type()
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() || f.Tag.Get("toml") == "-" {
				continue
			}
			fv := v.Field(i)
			if f.Tag.Get("spot") == "command" {
				for fv.Kind() == reflect.Pointer && !fv.IsNil() {
					fv = fv.Elem()
				}
				if fv.Kind() == reflect.String && strings.TrimSpace(fv.String()) != "" {
					out.commands = append(out.commands, Command{Where: join(at, key(f)), Line: fv.String()})
				}
				continue
			}
			if f.Tag.Get("spot") == "action" {
				for fv.Kind() == reflect.Pointer && !fv.IsNil() {
					fv = fv.Elem()
				}
				if fv.Kind() == reflect.Map && !fv.IsNil() {
					out.actions = append(out.actions, action(join(at, key(f)), fv))
				}
				continue
			}
			if f.Anonymous {
				walk(fv, at, out)
				continue
			}
			walk(fv, join(at, key(f)), out)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			walk(v.Index(i), fmt.Sprintf("%s[%d]", at, i+1), out)
		}
	case reflect.Map:
		ks := v.MapKeys()
		sort.Slice(ks, func(i, j int) bool { return fmt.Sprint(ks[i]) < fmt.Sprint(ks[j]) })
		for _, k := range ks {
			walk(v.MapIndex(k), join(at, fmt.Sprint(k)), out)
		}
	}
}

// FromFile is every command of one TOML file of a setup, read as what its name
// says: daemon.toml is the daemon's, any other a dialog, menu or include.
func FromFile(rel string, b []byte) ([]Command, error) {
	cs, _, err := Read(rel, b)
	return cs, err
}

// Read is FromFile, with the actions the file names too.
func Read(rel string, b []byte) ([]Command, []Action, error) {
	if err := shallow(b, maxDepth); err != nil {
		return nil, nil, err
	}
	var v any = &config.Config{}
	if filepath.Base(rel) == "daemon.toml" {
		v = &config.DaemonConfig{}
	}
	if err := toml.Unmarshal(b, v); err != nil {
		return nil, nil, err
	}
	var f found
	walk(reflect.ValueOf(v), "", &f)
	for i := range f.commands {
		f.commands[i].File = rel
	}
	for i := range f.actions {
		f.actions[i].File = rel
	}
	return f.commands, f.actions, nil
}

// action is the action of the table m, at where.
func action(where string, m reflect.Value) Action {
	a := Action{Where: where}
	var args []string
	ks := m.MapKeys()
	sort.Slice(ks, func(i, j int) bool { return fmt.Sprint(ks[i]) < fmt.Sprint(ks[j]) })
	for _, k := range ks {
		name, v := fmt.Sprint(k), m.MapIndex(k).Interface()
		if s, ok := v.(string); ok && name == "do" {
			a.Do = s
			continue
		}
		args = append(args, tomlKey(name)+" = "+tomlValue(v))
	}
	a.Args = strings.Join(args, ", ")
	return a
}

// tomlKey is a key as TOML writes it: bare where it can be.
func tomlKey(k string) string {
	if k != "" && strings.IndexFunc(k, func(r rune) bool {
		return !(r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '_' || r == '-')
	}) < 0 {
		return k
	}
	return fmt.Sprintf("%q", k)
}

// tomlValue is a value near enough as TOML writes it: lists in brackets, text
// quoted, tables in braces with their keys in order.
func tomlValue(v any) string {
	switch x := v.(type) {
	case string:
		return fmt.Sprintf("%q", x)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = tomlValue(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		ks := make([]string, 0, len(x))
		for k := range x {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		parts := make([]string, len(ks))
		for i, k := range ks {
			parts[i] = tomlKey(k) + " = " + tomlValue(x[k])
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	return fmt.Sprint(v)
}

// Kind is how far an approval of the setup reaches into what a command starts.
type Kind int

const (
	Covered    Kind = iota // a file in a covered folder, by its path
	ByName                 // a bare name, and a covered folder holds a program of that name
	NotCovered             // a program elsewhere: the system's, or a path outside what is covered
	Unchecked              // not a plain first word: spot cannot tell what it starts
)

func (k Kind) String() string {
	return [...]string{"covered", "covered where PATH finds it", "not covered", "not checked"}[k]
}

// Where a command's program leads.
type Target struct {
	Kind Kind
	Via  string // the wrappers before the program, as written: "uwsm-app --"; "" none
	Word string // the program's word, as written
	Path string // the file, inside the setup, where Covered or ByName
}

// FirstWord is the program a shell line starts, where the line begins with a
// plain word, or with wrappers whose words spot follows (internal/wrap) and
// then a plain word: no assignment before it, nothing the shell would expand
// or group. ok is false otherwise.
func FirstWord(line string) (word string, ok bool) {
	word, _, _, ok = program(line)
	return word, ok
}

// program is FirstWord, with the wrappers before it and the line from it on.
func program(line string) (word, via, from string, ok bool) {
	ws, at, ok := wrap.Unwrap(line)
	if !ok {
		// The wrapper whose words are not followed.
		w := line[ws[len(ws)-1]:]
		if i := strings.IndexAny(w, " \t"); i >= 0 {
			w = w[:i]
		}
		return w, "", "", false
	}
	if len(ws) > 0 {
		via = strings.TrimRight(line[ws[0]:at], " \t")
	}
	from = line[at:]
	if word, ok = firstWord(from); !ok {
		return word, via, from, false
	}
	// A line that starts more than its first program is not that program's:
	// what follows ; && | or a newline, or what $( ) and backticks run, are
	// not checked, so the line is not either.
	if strings.ContainsAny(line, ";&|`\n\r") || strings.Contains(line, "$(") || strings.Contains(line, "<(") || strings.Contains(line, ">(") {
		return word, via, from, false
	}
	// The shell's own words run what follows them, or change what runs.
	if shellWords[word] {
		return word, via, from, false
	}
	return word, via, from, true
}

// shellWords are the shell's reserved words and builtins: never a program
// from a covered folder, whatever a folder holds of that name.
var shellWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`! { } [[ ]] case do done elif else esac fi for function if in select then time until while
		. : alias bg break builtin cd command continue declare echo eval exec exit export false fc fg getopts hash jobs kill let
		local printf pwd read readonly return set shift source test [ times trap true type typeset ulimit umask unalias unset wait`) {
		shellWords[w] = true
	}
}

func firstWord(line string) (word string, ok bool) {
	line = strings.TrimLeft(line, " \t")
	// "$SPOT_CONFIG_DIR/quick.sh" state, as the docs write it: a quoted
	// first word, ended by its quote, holding nothing else to expand.
	if q := line[:min(1, len(line))]; q == `"` || q == "'" {
		inner, after, closed := strings.Cut(line[1:], q)
		if !closed || after != "" && !strings.ContainsAny(after[:1], " \t\n") || inner == "" {
			return inner, false
		}
		if q == "'" {
			// Nothing in single quotes is expanded: a variable is its name.
			if strings.HasPrefix(inner, "~") || strings.ContainsFunc(inner, func(r rune) bool { return !plainRune(r) && r != ' ' }) {
				return inner, false
			}
			return inner, true
		}
		word, ok := firstWord(strings.ReplaceAll(inner, " ", "\x00"))
		return strings.ReplaceAll(word, "\x00", " "), ok && !strings.ContainsAny(inner, "\t\n~")
	}
	end := strings.IndexAny(line, " \t\n")
	if end < 0 {
		end = len(line)
	}
	word = line[:end]
	if word == "" {
		return "", false
	}
	// A leading variable that only names a folder is allowed; anything else
	// that a shell would change is not a plain word.
	rest := word
	for _, v := range []string{"$SPOT_CONFIG_DIR/", "${SPOT_CONFIG_DIR}/", "$HOME/", "${HOME}/", "~/"} {
		if after, found := strings.CutPrefix(word, v); found {
			rest = after
			break
		}
	}
	if strings.ContainsAny(rest, "$`\"'\\;|&()<>{}*?[]=!#~") {
		return word, false
	}
	return word, true
}

// plainRune is what a program's name or path is made of.
func plainRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./+,:@%", r)
}

// Setup is what Classify knows of the setup.
type Setup struct {
	Folder string   // links resolved
	Covers []string // folders inside it
	Home   string   // the user's home, for ~ and $HOME
	Has    func(rel string) bool
}

// coveredDir reports whether rel, a folder inside the setup, is a covered
// folder or inside one.
func (s Setup) coveredDir(rel string) bool {
	for _, c := range s.Covers {
		if rel == c || strings.HasPrefix(rel, c+"/") {
			return true
		}
	}
	return false
}

// inside is rel of path within the covered folders, or "".
func (s Setup) inside(path string) string {
	rel, err := filepath.Rel(s.Folder, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return ""
	}
	for _, c := range s.Covers {
		if strings.HasPrefix(rel, c+"/") {
			return rel
		}
	}
	return ""
}

// Classify says where the command line of a config, at configRel inside the
// setup, leads. Links are followed with the rights of whoever calls it.
func (s Setup) Classify(configRel, line string) Target {
	word, via, from, ok := program(line)
	if !ok {
		return Target{Kind: Unchecked, Via: via, Word: word}
	}
	t := s.classify(configRel, word, strings.HasPrefix(strings.TrimLeft(from, " \t"), `"`))
	t.Via = via
	return t
}

// classify is where a program's word leads; quoted is whether it was in
// double quotes.
func (s Setup) classify(configRel, word string, quoted bool) Target {
	// Unquoted, a variable holding a space, tab or pattern is split or
	// expanded by the shell into something else.
	odd := func(v string) bool { return !quoted && strings.ContainsAny(v, " \t\n*?[") }
	var path string
	switch {
	case strings.HasPrefix(word, "$SPOT_CONFIG_DIR/"), strings.HasPrefix(word, "${SPOT_CONFIG_DIR}/"):
		// It is the folder of the config that was opened, which for an
		// include is any covered folder above it, and for daemon.toml
		// none. Covered only where it is covered from each of them.
		if filepath.Base(configRel) == "daemon.toml" || odd(s.Folder) {
			return Target{Kind: Unchecked, Word: word}
		}
		_, rest, _ := strings.Cut(word, "/")
		var first Target
		for dir := filepath.Dir(configRel); ; dir = filepath.Dir(dir) {
			t := s.at(word, filepath.Join(s.Folder, dir, rest))
			if t.Kind != Covered {
				return Target{Kind: NotCovered, Word: word}
			}
			if first.Path == "" {
				first = t
			}
			// The config opened is approved only inside a covered folder,
			// so its folder is no higher than one.
			if up := filepath.Dir(dir); dir == "." || !s.coveredDir(up) {
				break
			}
		}
		return first
	case strings.HasPrefix(word, "~/"), strings.HasPrefix(word, "$HOME/"), strings.HasPrefix(word, "${HOME}/"):
		if odd(s.Home) && !strings.HasPrefix(word, "~/") {
			return Target{Kind: Unchecked, Word: word}
		}
		_, rest, _ := strings.Cut(word, "/")
		path = filepath.Join(s.Home, rest)
	case filepath.IsAbs(word):
		path = filepath.Clean(word)
	case strings.Contains(word, "/"):
		// Relative to wherever the command happens to run.
		return Target{Kind: NotCovered, Word: word}
	default:
		for _, c := range s.Covers {
			if rel := filepath.Join(c, word); s.Has != nil && s.Has(rel) {
				return Target{Kind: ByName, Word: word, Path: rel}
			}
		}
		return Target{Kind: NotCovered, Word: word}
	}
	return s.at(word, path)
}

// at is where the program at path is, links followed.
func (s Setup) at(word, path string) Target {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if !errors.Is(err, os.ErrNotExist) {
		return Target{Kind: NotCovered, Word: word}
	}
	if rel := s.inside(path); rel != "" {
		return Target{Kind: Covered, Word: word, Path: rel}
	}
	return Target{Kind: NotCovered, Word: word}
}

// maxDepth is how deeply arrays and inline tables may nest in a file read here:
// far more than any config needs, and far less than would exhaust the parser.
const maxDepth = 64

// shallow refuses TOML nested deeper than max, counting brackets and braces
// outside strings and comments.
func shallow(b []byte, max int) error {
	depth := 0
	for i := 0; i < len(b); i++ {
		switch c := b[i]; c {
		case '#':
			for i < len(b) && b[i] != '\n' {
				i++
			}
		case '"', '\'':
			q := c
			multi := i+2 < len(b) && b[i+1] == q && b[i+2] == q
			if multi {
				i += 3
				for i+2 < len(b) && !(b[i] == q && b[i+1] == q && b[i+2] == q) {
					if q == '"' && b[i] == '\\' {
						i++
					}
					i++
				}
				i += 2
				continue
			}
			for i++; i < len(b) && b[i] != q && b[i] != '\n'; i++ {
				if q == '"' && b[i] == '\\' {
					i++
				}
			}
		case '[', '{':
			if depth++; depth > max {
				return fmt.Errorf("nested more than %d deep", max)
			}
		case ']', '}':
			if depth > 0 {
				depth--
			}
		}
	}
	return nil
}
