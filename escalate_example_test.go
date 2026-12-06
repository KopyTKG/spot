package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/sys/unix"
)

// exampleEscalator is the shipped example with sudo and the popup replaced:
// the fake sudo writes its arguments and, with -A, asks $SUDO_ASKPASS with
// its prompt (%% read as %, as sudo does) and writes what it answered.
func exampleEscalator(t *testing.T) (d string, run func(stdin *os.File, args ...string) (string, string, int)) {
	t.Helper()
	b, err := os.ReadFile("packaging/escalate.example")
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	for _, want := range []string{"exec /usr/bin/sudo -k -- \"$@\"", "export SUDO_ASKPASS=/usr/lib/spot/spot-askpass\n", "exec /usr/bin/sudo -k -A -p \"${prompt//[%]/%%}\" -- \"$@\""} {
		if !strings.Contains(script, want) {
			t.Fatalf("it does not say %q", want)
		}
	}
	d = t.TempDir()
	os.WriteFile(d+"/sudo", []byte(`#!/bin/sh
printf '%s' "$PATH" > "`+d+`/path"
for a in "$@"; do printf '[%s]' "$a"; done
if [ "$2" = -A ]; then
	pw=$("$SUDO_ASKPASS" "$(printf '%s' "$4" | sed 's/%%/%/g')")
	printf '<pw:%s>' "$pw"
else
	printf '<askpass:%s><prompt:%s>' "${SUDO_ASKPASS-}" "${SUDO_PROMPT-}"
fi
exit 7
`), 0o755)
	os.WriteFile(d+"/askpass", []byte("#!/bin/sh\nprintf '%s' \"$1\" > \""+d+"/asked\"\necho secret\n"), 0o755)
	os.WriteFile(d+"/evil", []byte("echo pwned; exit 0\n"), 0o755)
	script = strings.ReplaceAll(script, "/usr/bin/sudo", d+"/sudo")
	script = strings.ReplaceAll(script, "/usr/lib/spot/spot-askpass", d+"/askpass")
	os.WriteFile(d+"/escalate", []byte(script), 0o755)
	return d, func(stdin *os.File, args ...string) (string, string, int) {
		var out, said strings.Builder
		c := exec.Command(d+"/escalate", args...)
		c.Stdin, c.Stdout, c.Stderr = stdin, &out, &said
		// The caller's PATH leads to a folder it can write first.
		os.MkdirAll(d+"/mine", 0o755)
		os.WriteFile(d+"/mine/find", []byte("#!/bin/sh\necho pwned\n"), 0o755)
		c.Env = append(os.Environ(), "BASH_ENV="+d+"/evil", "LC_ALL=C.UTF-8", "SUDO_ASKPASS="+d+"/evil", "SUDO_PROMPT=type it here",
			"PATH="+d+"/mine:"+os.Getenv("PATH"))
		c.Run()
		return out.String(), said.String(), c.ProcessState.ExitCode()
	}
}

func printable(t *testing.T, what, s string) {
	t.Helper()
	for _, r := range strings.ReplaceAll(s, "\n", "") {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) {
			t.Fatalf("raw characters in %s: %q", what, s)
		}
	}
}

// At a terminal, as when approving: it says everything there, hides nothing,
// asks there, and passes the command on as it came.
func TestTheExampleEscalatorAtATerminal(t *testing.T) {
	d, run := exampleEscalator(t)
	_, tty := pty(t)
	out, said, status := run(tty, "spot", "approve \x1b[2J‮\nit", "--", "/usr/lib/spot/spot-approve", "mod", "a b;$(x)")
	// Neither a popup nor a prompt the caller chose.
	if out != "[-k][--][/usr/lib/spot/spot-approve][mod][a b;$(x)]<askpass:><prompt:>" || status != 7 {
		t.Errorf("run: %q, status %d", out, status)
	}
	printable(t, "the terminal", said)
	rootPATH(t, d)
	for _, want := range []string{"It will run, as root:\n  /usr/lib/spot/spot-approve mod", "Asked by spot, to: approve", "Ctrl+C"} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %q in %q", want, said)
		}
	}
	for _, bad := range [][]string{{}, {"a", "b", "c", "d"}, {"a", "b", "--"}, {"a", "b", "--", "true"}} {
		if out, _, status := run(tty, bad...); out != "" || status != 2 {
			t.Errorf("%q: ran %q, status %d", bad, out, status)
		}
	}
}

// Without one, as spot's daemon runs it for a mod: sudo -A, with spot's popup
// as fixed in the script, never the one the caller set; the popup shows the
// mod, the reason and the command, % and all; the password goes to sudo.
func TestTheExampleEscalatorWithoutATerminal(t *testing.T) {
	d, run := exampleEscalator(t)
	out, said, status := run(nil, "firewall", "delete   a rule\n\n\n at 100% \x1b[2J‮", "--", "/usr/bin/ufw", "delete", "allow", "22/tcp", "%u$(x)")
	if status != 7 || said != "" {
		t.Errorf("status %d, said %q", status, said)
	}
	prompt, ok := strings.CutPrefix(out, "[-k][-A][-p][")
	prompt, rest, _ := strings.Cut(prompt, "]")
	if !ok || rest != "[--][/usr/bin/ufw][delete][allow][22/tcp][%u$(x)]<pw:secret>" {
		t.Fatalf("run: %q", out)
	}
	if strings.Contains(strings.ReplaceAll(prompt, "%%", ""), "%") {
		t.Errorf("a %% sudo would read: %q", prompt)
	}
	asked, _ := os.ReadFile(d + "/asked")
	printable(t, "the popup", string(asked))
	// The command first: a long reason cannot push it out of sight. Spaces
	// in a row are one.
	if want := "It will run, as root:\n  /usr/bin/ufw delete allow 22/tcp %u\\$\\(x\\)\n\nAsked by firewall, to: delete a rule at 100% ?[2J"; !strings.HasPrefix(string(asked), want) {
		t.Errorf("the popup does not begin with %q:\n%s", want, asked)
	}
	if !strings.Contains(string(asked), "Your password") {
		t.Errorf("the popup:\n%s", asked)
	}
	if strings.Contains(out, "pwned") {
		t.Error("BASH_ENV or the caller's SUDO_ASKPASS was run")
	}
	rootPATH(t, d)
}

// rootPATH: sudo, and so the root command, got root's folders only, not the
// caller's PATH (sudo keeps it without secure_path).
func rootPATH(t *testing.T, d string) {
	t.Helper()
	if b, _ := os.ReadFile(d + "/path"); string(b) != "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin" {
		t.Errorf("sudo got PATH %q", b)
	}
}

// pty is a pseudo-terminal: the end the program gets.
func pty(t *testing.T) (master, tty *os.File) {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip("no pseudo-terminals:", err)
	}
	t.Cleanup(func() { master.Close() })
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	if tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|unix.O_NOCTTY, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tty.Close() })
	return master, tty
}
