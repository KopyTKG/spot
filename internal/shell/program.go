package shell

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"

	"gitlab.com/KopyTKG/spot/internal/wrap"
)

// What a line starts can be told only when it starts with a plain word: a
// program's name or path, as the shell would find it. Anything else (VAR=x
// first, exec, a subshell, quotes, a pattern) is not followed: what it starts
// counts as not covered (#56).

// builtin are the words sh runs itself, or reads as part of its grammar: none
// of them is a program found on PATH, whatever PATH holds.
var builtin = map[string]bool{
	"!": true, "{": true, "}": true, "case": true, "do": true, "done": true, "elif": true, "else": true,
	"esac": true, "fi": true, "for": true, "if": true, "in": true, "then": true, "until": true, "while": true,
	".": true, ":": true, "[": true, "alias": true, "bg": true, "break": true, "cd": true,
	"command": true, "continue": true, "echo": true, "eval": true, "exec": true, "exit": true, "export": true,
	"false": true, "fc": true, "fg": true, "getopts": true, "hash": true, "jobs": true, "kill": true,
	"local": true, "printf": true, "pwd": true, "read": true, "readonly": true, "return": true, "set": true,
	"shift": true, "source": true, "test": true, "times": true, "trap": true, "true": true, "type": true,
	"ulimit": true, "umask": true, "unalias": true, "unset": true, "wait": true,
}

// defaultPath is where sh looks for programs when PATH is not set at all.
const defaultPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// FirstWord is the word line starts with, when it is a plain one that names a
// program, with its quotes taken off. Plain is one of:
//
//   - only letters, digits and _ - . / + , : @ % ~, with a $NAME or ${NAME}
//     at most at its start;
//   - the same wholly in double quotes, spaces allowed, the name at its start
//     only $SPOT_CONFIG_DIR or $HOME followed by a /, as docs/toml.md shows;
//   - anything wholly in single quotes with no $ ` \ in it and no ~ first.
//
// It ends where the line or the first command does. The one definition of a
// plain first word: kept in this function so that it can be shared.
//
// Behind a wrapper whose words spot follows (internal/wrap: uwsm-app --,
// setsid, systemd-run --user, env, xdg-terminal-exec) it is the plain word of
// the program the wrapper starts; ok is false where the wrapper's words are not
// followed.
func FirstWord(line string) (string, bool) {
	w, _, ok := firstWord(line)
	return w, ok
}

// firstWord is FirstWord, and whether the word was quoted.
func firstWord(line string) (w string, quoted, ok bool) {
	_, at, ok := wrap.Unwrap(line)
	if !ok {
		return "", false, false
	}
	return plainWord(line[at:])
}

// pathRune is what a plain word holds besides letters and digits.
func pathRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./+,:@%~", r)
}

// ends is where an unquoted word ends.
const ends = " \t\n;&|<>)"

// plainWord is the plain word line starts with, and whether it was quoted: a quoted value is
// not split, nor matched against files.
func plainWord(line string) (w string, quoted, ok bool) {
	line = strings.TrimLeft(line, " \t\n")
	if q := line[:min(1, len(line))]; q == `"` || q == "'" {
		end := strings.Index(line[1:], q)
		if end < 0 {
			return "", false, false
		}
		w = line[1 : 1+end]
		if after := line[2+end:]; after != "" && !strings.ContainsRune(ends, rune(after[0])) {
			return "", false, false // the word goes on past its quotes
		}
		if w == "" || strings.HasPrefix(w, "~") || strings.ContainsAny(w, "\n") {
			return "", false, false
		}
		if q == "'" {
			if strings.ContainsAny(w, "$`\\") || strings.ContainsFunc(w, func(r rune) bool { return !unicode.IsPrint(r) }) {
				return "", false, false
			}
			return w, true, !builtin[w]
		}
		rest := w
		if strings.HasPrefix(w, "$") {
			name, after, ok := variable(w)
			if !ok || name != "SPOT_CONFIG_DIR" && name != "HOME" || !strings.HasPrefix(after, "/") {
				return "", false, false
			}
			rest = after
		}
		if strings.ContainsFunc(rest, func(r rune) bool { return r != ' ' && !pathRune(r) }) {
			return "", false, false
		}
		return w, true, !builtin[w]
	}
	end := strings.IndexFunc(line, func(r rune) bool { return strings.ContainsRune(ends, r) })
	if end < 0 {
		end = len(line)
	}
	w = line[:end]
	rest := w
	if strings.HasPrefix(w, "$") {
		_, after, ok := variable(w)
		if !ok {
			return "", false, false
		}
		rest = after
	}
	if w == "" || builtin[w] || strings.ContainsFunc(rest, func(r rune) bool { return !pathRune(r) }) {
		return "", false, false
	}
	if strings.HasPrefix(w, "~") && w != "~" && !strings.HasPrefix(w, "~/") {
		return "", false, false // ~someone
	}
	return w, false, true
}

// variable splits a word that starts with $NAME or ${NAME}.
func variable(w string) (name, rest string, ok bool) {
	s, braced := strings.CutPrefix(w[1:], "{")
	n := strings.IndexFunc(s, func(r rune) bool { return !(r == '_' || r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r))) })
	if n < 0 {
		n = len(s)
	}
	name, rest = s[:n], s[n:]
	if braced {
		if rest, ok = strings.CutPrefix(rest, "}"); !ok {
			return "", "", false
		}
	}
	if name == "" || unicode.IsDigit(rune(name[0])) {
		return "", "", false
	}
	return name, rest, true
}

// lookup is name's value in env, the last one as exec would keep. env nil is
// spot's own, as a command given none inherits it.
func lookup(env []string, name string) (string, bool) {
	if env == nil {
		return os.LookupEnv(name)
	}
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], name+"="); ok {
			return v, true
		}
	}
	return "", false
}

// Program is the file line would start, found as sh would find it: the plain
// first word with its $NAME or ~ put in, made absolute against dir, or looked
// for on the PATH of env. Links are not followed, nor is the path cleaned. ok
// is false where the line does not start with a plain word, or names no file
// that is there.
//
// Behind wrappers it is the program they start, as FirstWord says.
func Program(line string, env []string, dir string) (path string, ok bool) {
	w, quoted, ok := firstWord(line)
	if !ok {
		return "", false
	}
	return resolve(w, quoted, env, dir)
}

// Programs is every file line starts by its words: each wrapper it starts
// with, then the program behind them, as Program finds it. What cannot be
// told, or names no file, is left out.
func Programs(line string, env []string, dir string) []string {
	ws, at, ok := wrap.Unwrap(line)
	var out []string
	for _, i := range ws {
		if w, quoted, good := plainWord(line[i:]); good {
			if p, found := resolve(w, quoted, env, dir); found {
				out = append(out, p)
			}
		}
	}
	if ok {
		if w, quoted, good := plainWord(line[at:]); good {
			if p, found := resolve(w, quoted, env, dir); found {
				out = append(out, p)
			}
		}
	}
	return out
}

// resolve is the file the plain word w names, as sh finds it.
func resolve(w string, quoted bool, env []string, dir string) (string, bool) {
	switch {
	case strings.HasPrefix(w, "$"):
		name, rest, _ := variable(w)
		v, _ := lookup(env, name)
		// A value sh would split or match against files is not followed.
		if !quoted && strings.ContainsAny(v, " \t\n*?[") {
			return "", false
		}
		w = v + rest
	case w == "~" || strings.HasPrefix(w, "~/"):
		home, ok := lookup(env, "HOME")
		if !ok || home == "" {
			return "", false
		}
		w = home + w[1:]
	}
	if w == "" {
		return "", false
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}
	if strings.Contains(w, "/") {
		// Not cleaned: a/../b is b only when a is no link, as the kernel sees it.
		if !filepath.IsAbs(w) {
			w = dir + "/" + w
		}
		if _, err := os.Lstat(w); err != nil {
			return "", false
		}
		return w, true
	}
	list, set := lookup(env, "PATH")
	if !set {
		list = defaultPath
	}
	for _, d := range filepath.SplitList(list) {
		if d == "" {
			d = "."
		}
		if !filepath.IsAbs(d) {
			d = filepath.Join(dir, d)
		}
		p := filepath.Join(d, w)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && unix.Access(p, unix.X_OK) == nil {
			return p, true
		}
	}
	return "", false
}
