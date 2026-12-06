// Package escalate is the one way anything of spot's gets root: the user's
// escalator, a script of theirs at /etc/spot/escalate that says who asks, why
// and for exactly what, asks for the password that time and runs that one
// command (F15). spot contains no sudo.
//
// It is used by the writer of approvals (spot mods allow, spot configs allow)
// and by root commands of mods (root.run, #37). The escalator, and every
// folder above it, must belong to root and be writable by no one else: else
// anything running as the user could change what is run with their password.
package escalate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// Where the escalator is, and whose it must be. Variables for the tests
// alone: nothing in a file, a variable or a flag changes them (F20).
var (
	Escalator = "/etc/spot/escalate"
	By        rootonly.Check // zero: root's, all the way up
)

// Example is the shipped example, which is not installed as the escalator.
const Example = "/usr/share/spot/escalate.example"

// Usable says why the escalator cannot be used, nil when it can. need says
// what needs it, for the message: "approving", "a root command of a mod".
func Usable(need string) error {
	err := By.Program(Escalator)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf(`%s needs %s, a script of yours that asks for your password and runs one command as root.
Read the example, then install it yourself:
  less %s
  sudo install -D -m 755 -o root -g root %s %s`, need, Escalator, Example, Example, Escalator)
	case err != nil:
		return fmt.Errorf("%s is not used: %w", Escalator, err)
	}
	return nil
}

// Command is the escalator asked to run argv as root, for requester (a mod's
// name, or "spot") and reason: `escalate <requester> <reason> -- <argv...>`,
// as separate arguments and never as a shell line. argv[0] is a full path.
// The caller sets its input and output and starts it.
func Command(need, requester, reason string, argv ...string) (*exec.Cmd, error) {
	if err := Usable(need); err != nil {
		return nil, err
	}
	if len(argv) == 0 || !filepath.IsAbs(argv[0]) {
		return nil, errors.New("a root command is run by its full path")
	}
	cmd := exec.Command(Escalator, append([]string{requester, reason, "--"}, argv...)...)
	cmd.Env = Environ(os.Environ())
	return cmd, nil
}

// RootPATH is the PATH a root command finds programs on: root's folders only.
// sudo keeps the caller's PATH unless sudoers sets secure_path. Arch's default
// sudoers sets it, but an edited one, another distribution or another
// escalator (doas) may not, and many root commands are scripts that run others
// by name (paccache runs find, xargs, rm): with the daemon's PATH, a program
// you could write (~/.local/bin, a mise shim) would run as root. spot does not
// depend on secure_path. The sbin folders are for systems where they are
// folders of their own; on Arch they lead to /usr/bin.
const RootPATH = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Environ is env with PATH set to RootPATH, whatever it was: what the
// escalator, and so sudo, gets.
func Environ(env []string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PATH=") {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+RootPATH)
}
