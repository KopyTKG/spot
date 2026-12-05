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

	"github.com/pelletier/go-toml/v2"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// Command is one command of a config, and where it is written.
type Command struct {
	File  string // the config, by its path inside the setup
	Where string // the key, as written: "page.main.entry[2].exec"
	Line  string
}

// In is every command in v, a config as read, in the order of its keys.
func In(v any) []Command {
	var out []Command
	walk(reflect.ValueOf(v), "", &out)
	return out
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

func walk(v reflect.Value, at string, out *[]Command) {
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
					*out = append(*out, Command{Where: join(at, key(f)), Line: fv.String()})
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
	var v any = &config.Config{}
	if filepath.Base(rel) == "daemon.toml" {
		v = &config.DaemonConfig{}
	}
	if err := toml.Unmarshal(b, v); err != nil {
		return nil, err
	}
	out := In(v)
	for i := range out {
		out[i].File = rel
	}
	return out, nil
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

// Where a command's first word leads.
type Target struct {
	Kind Kind
	Word string // the first word, as written
	Path string // the file, inside the setup, where Covered or ByName
}

// FirstWord is the program a shell line starts, where the line begins with a
// plain word: no assignment before it, nothing the shell would expand or
// group. ok is false otherwise.
func FirstWord(line string) (word string, ok bool) {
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
			if strings.ContainsAny(inner, "$`\\\n") || strings.HasPrefix(inner, "~") {
				return inner, false
			}
			return inner, true
		}
		word, ok := FirstWord(strings.ReplaceAll(inner, " ", "\x00"))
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

// Setup is what Classify knows of the setup.
type Setup struct {
	Folder string   // links resolved
	Covers []string // folders inside it
	Home   string   // the user's home, for ~ and $HOME
	Has    func(rel string) bool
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
	word, ok := FirstWord(line)
	if !ok {
		return Target{Kind: Unchecked, Word: word}
	}
	var path string
	switch {
	case strings.HasPrefix(word, "$SPOT_CONFIG_DIR/"), strings.HasPrefix(word, "${SPOT_CONFIG_DIR}/"):
		_, rest, _ := strings.Cut(word, "/")
		path = filepath.Join(s.Folder, filepath.Dir(configRel), rest)
	case strings.HasPrefix(word, "~/"), strings.HasPrefix(word, "$HOME/"), strings.HasPrefix(word, "${HOME}/"):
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
