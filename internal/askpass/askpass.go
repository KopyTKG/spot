// Package askpass is spot-askpass: the password popup of root commands (#37).
//
// spot's daemon has no terminal. When a mod asks for a root command, the
// escalator (packaging/escalate.example) runs `sudo -k -A -p <prompt>` with
// SUDO_ASKPASS set, in the script itself, to /usr/lib/spot/spot-askpass: a
// link to spot, which sees the name it was run by. sudo runs it as you, with
// the prompt as its one argument, and reads the password from its output: the
// password goes from this popup to sudo alone. The mod never sees it, nor does
// spot's daemon.
//
// The popup is an ordinary spot dialog with a password item, shown by this
// process itself as every dialog with a password is (never through the
// daemon), in the middle of the screen, taking the keyboard. It shows the
// prompt the escalator wrote: which mod asks, why, and the command in full.
// Any program running as you could draw a popup like it; this does not guard
// against that.
//
// Its look is spot's own, and root may change it: Style.
package askpass

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// Name is the file name spot is run by as the popup.
const Name = "spot-askpass"

// How much of a prompt is shown: of the command's lines (a longer command is
// refused, not cut: see Run), of each other line, and of those in all.
const (
	maxCommand = 16000
	maxLine    = 300
	maxPrompt  = 2000
)

// The popup's stylesheet, and whose it must be. Variables for the tests alone:
// nothing in a file, a variable or a flag changes them.
var (
	StyleFile = "/etc/spot/askpass.css"
	By        rootonly.Check // zero: root's, all the way up
)

// maxStyle is the largest stylesheet read.
const maxStyle = 1 << 20

// Style is what StyleFile says, "" when there is none. It is used only when it
// and every folder above it are root's alone: CSS can hide text, so a
// stylesheet of yours would let anything running as you hide the command the
// popup asks you to read. One that is not used is said to errs.
func Style(errs io.Writer) string {
	err := By.File(StyleFile)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	var b []byte
	if err == nil {
		b, err = config.ReadSmall(StyleFile, maxStyle)
	}
	if err != nil {
		fmt.Fprintf(errs, "%s: %s is not used: %v\n", Name, StyleFile, err)
		return ""
	}
	return string(b)
}

// Show shows a dialog as `spot --oneshot` does and returns its answer. spot
// sets it (daemon.RunOneshot); tests set what opens no window. Unset, there is
// no popup.
var Show func(protocol.Request) protocol.Response

// Prompt is what is shown of the prompt sudo passes: new lines kept, any
// other character that is not plainly printable written as ?. A line begun
// with two spaces is the command, as the escalator writes it: never cut (Run
// refuses one longer than maxCommand). Any
// other line is cut at maxLine, and past maxPrompt of them in all the rest is
// left out: a long reason cannot push the command out of sight.
func Prompt(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == ' ' || unicode.IsPrint(r) && !unicode.Is(unicode.Cf, r) {
			return r
		}
		return '?'
	}, s)
	var out []string
	other, cut := 0, false
	for _, l := range strings.Split(s, "\n") {
		n := utf8.RuneCountInString(l)
		if strings.HasPrefix(l, "  ") {
			out = append(out, l)
			continue
		}
		if n > maxLine {
			l, n = string([]rune(l)[:maxLine])+"...", maxLine
		}
		if other += n; other > maxPrompt {
			if !cut {
				out, cut = append(out, "..."), true
			}
			continue
		}
		out = append(out, l)
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

// commandLength is how many characters of prompt are the command's lines.
func commandLength(prompt string) (n int) {
	for _, l := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(l, "  ") {
			n += utf8.RuneCountInString(l)
		}
	}
	return n
}

// Config is the popup's dialog for prompt.
func Config(prompt string) []byte {
	return []byte(`# spot-askpass: the password popup of a root command
title    = "Root password"
anchor   = "center"
width    = 600
keyboard = "exclusive"
footer   = "Enter runs it as root · Esc refuses"

[opacity]
outside = 100

[[items]]
type  = "password"
id    = "pw"
label = ` + quote(Prompt(prompt)) + `

[submit]
stdout = "{pw}"
`)
}

// quote is s as a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\u%04X`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Run is spot run as spot-askpass, with sudo's prompt as its one argument. It
// writes the password and a new line to out, and ends with 0; refused, with
// 1, and writes nothing there.
func Run(args []string, env []string, out, errs io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintf(errs, "usage: %s <prompt>\nsudo runs it, with -A, from your escalator: it asks for the password in a popup.\n", Name)
		return 2
	}
	if Show == nil {
		fmt.Fprintf(errs, "%s: no popup can be shown here\n", Name)
		return 1
	}
	// A command the popup could not show in full is not asked about: what is
	// run as root must be what is read.
	if n := commandLength(args[0]); n > maxCommand {
		fmt.Fprintf(errs, "%s: refused: the command is %d characters, more than the %d a popup shows\n", Name, n, maxCommand)
		return 1
	}
	// Written where only you can read it, and gone when the popup is.
	base := os.Getenv("XDG_RUNTIME_DIR")
	if base == "" {
		base = os.TempDir()
	}
	dir, err := os.MkdirTemp(base, Name+"-")
	if err != nil {
		fmt.Fprintf(errs, "%s: %v\n", Name, err)
		return 1
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "askpass.toml")
	if err := os.WriteFile(path, Config(args[0]), 0o600); err != nil {
		fmt.Fprintf(errs, "%s: %v\n", Name, err)
		return 1
	}
	r := Show(protocol.Request{Op: protocol.OpShow, Version: protocol.Version, Config: path, Env: own(env), Dir: "/"})
	if r.Code != protocol.ExitSubmitted {
		if r.Fault {
			fmt.Fprintf(errs, "%s: %s", Name, r.Stderr)
		}
		return 1
	}
	if _, err := io.WriteString(out, r.Stdout); err != nil {
		return 1
	}
	return 0
}

// own is env without what changes a dialog from outside it (SPOT_TITLE,
// SPOT_FOOTER, SPOT_PLACEHOLDER, SPOT_BACK...): the popup says what the
// escalator wrote, and nothing else.
func own(env []string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, "SPOT_") {
			out = append(out, kv)
		}
	}
	return out
}
