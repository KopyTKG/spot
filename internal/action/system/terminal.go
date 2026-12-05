package system

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"gitlab.com/KopyTKG/spot/internal/action"
	"gitlab.com/KopyTKG/spot/internal/modperm"
)

// terminalForMods is why a config cannot name terminal.open.
const terminalForMods = "it is for mods: a menu entry runs its command itself (terminal = ...)"

// terminal: a command listed in full in [permissions.terminal], in the
// user's terminal (xdg-terminal-exec). The mod gives no command text: it
// names the entry by its program's file name ("htop" for "htop -d 10"), and
// spot runs that entry, exactly as approved, and nothing else. So a mod may
// list one command per program.
//
// The entry is words split at spaces, with no shell: no quotes, variables,
// patterns, pipes or ;, and a line holding any is refused rather than read
// some other way than it looks. Its program is a full path, "~/" first, or a
// name in /usr/bin, never one found on PATH; xdg-terminal-exec is given that
// path. The trap is that the program runs outside the sandbox: dangerous,
// typed in full at approval; and it is refused when the program, or any file
// a word names (pathsIn; a bare word as a file in /, where it runs), is in a
// folder any approved mod may write, or while one may write what chooses the
// terminal (desktopDirs): else a mod could change what runs. A file named
// relative to where it runs is refused.
//
// A config has no such table: a menu entry runs a command itself, and a
// config that names terminal.open does not open (terminalForMods).
func init() {
	action.Register(action.Spec{
		Do: "terminal.open", Kind: "terminal", Target: "program", Named: entryName, Params: []action.Param{
			{Name: "program", Type: action.Name, About: "the file name of the program of an entry of [permissions.terminal]"},
		},
		Dangerous: "runs this command in your terminal, outside the sandbox",
		About:     "run the listed command of this program in your terminal",
		ModsOnly:  terminalForMods,
	}, func(_ context.Context, c action.Checked) (any, error) {
		if c.Asker.Config || c.Entry == "" {
			return nil, errors.New("terminal.open: " + terminalForMods)
		}
		argv, err := terminalArgv(c.Asker, c.Entry)
		if err != nil {
			return nil, err
		}
		return nil, start(terminalStart, "xdg-terminal-exec", argv...)
	})
}

// shellRunes are what a shell would read as more than a word; ~ is let stand
// only at a word's start, before a /.
const shellRunes = "\"'`$\\|&;<>(){}[]*?!#~"

// commandWords are the words of an entry, or why it is not one spot runs.
func commandWords(entry string) ([]string, error) {
	words := strings.Split(entry, " ")
	if strings.ContainsFunc(entry, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return nil, errors.New("holds control or invisible characters")
	}
	for _, w := range words {
		if w == "" {
			return nil, errors.New("words are split by one space each")
		}
		if strings.ContainsAny(strings.TrimPrefix(w, "~/"), shellRunes) {
			return nil, fmt.Errorf("%q: no shell runs it, so quotes, $, ~, patterns, pipes and ; are not read: write words only", w)
		}
	}
	if strings.HasPrefix(words[0], "-") {
		return nil, errors.New("starts with an option")
	}
	return words, nil
}

// entryName is the name a request gives an entry: its program's file name.
func entryName(entry string) string {
	words, err := commandWords(entry)
	if err != nil {
		return ""
	}
	if name := filepath.Base(words[0]); action.PlainName(name) {
		return name
	}
	return ""
}

// program is the file a command's first word names: a full path, or a
// name in /usr/bin.
func program(word string, vars map[string]string) (string, error) {
	if !strings.ContainsRune(word, '/') {
		return filepath.Join(binDir, word), nil
	}
	if !strings.HasPrefix(word, "/") && !strings.HasPrefix(word, "~/") {
		return "", fmt.Errorf("%q: a program is a full path, or a name in %s", word, binDir)
	}
	return modperm.Expand(word, vars)
}

// terminalArgv is what xdg-terminal-exec is given for entry: "--", the
// program's path and the entry's other words.
func terminalArgv(a action.Asker, entry string) ([]string, error) {
	words, err := commandWords(entry)
	if err != nil {
		return nil, fmt.Errorf("terminal %q: %w", entry, err)
	}
	vars := modperm.Vars(Getenv)
	prog, err := program(words[0], vars)
	if err != nil {
		return nil, fmt.Errorf("terminal %q: %w", entry, err)
	}
	if st, err := os.Stat(prog); err != nil || !st.Mode().IsRegular() || st.Mode()&0o111 == 0 {
		return nil, fmt.Errorf("terminal %q: there is no program %s", entry, prog)
	}
	folders, err := writable(a)
	if err != nil {
		return nil, fmt.Errorf("terminal %q: %w", entry, err)
	}
	if err := notWritable(folders, "the program", prog); err != nil {
		return nil, fmt.Errorf("terminal %q: %w", entry, err)
	}
	if err := desktopNotReached(folders); err != nil {
		return nil, fmt.Errorf("terminal %q: %w", entry, err)
	}
	args := words[1:]
	for i, w := range args {
		// A word that names a file may be a script the program runs, or a
		// list of folders it loads from.
		if strings.HasPrefix(w, "~/") {
			p, err := modperm.Expand(w, vars)
			if err != nil {
				return nil, fmt.Errorf("terminal %q: %w", entry, err)
			}
			args[i] = p
		}
		abs, rel := pathsIn(args[i])
		if len(rel) > 0 {
			return nil, fmt.Errorf("terminal %q: %q: a file is named by its full path, or ~/ first", entry, rel[0])
		}
		if !strings.ContainsRune(args[i], '/') {
			// Run in /: a bare word is a file there, if one.
			abs = append(abs, filepath.Join("/", args[i]))
		}
		for _, p := range abs {
			if err := notWritable(folders, "the file", p); err != nil {
				return nil, fmt.Errorf("terminal %q: %w", entry, err)
			}
		}
	}
	return append([]string{"--", prog}, args...), nil
}
