package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode"
)

// The shipped example, with sudo replaced: it shows everything, hides nothing
// and passes the command on as it came.
func TestTheExampleEscalator(t *testing.T) {
	b, err := os.ReadFile("packaging/escalate.example")
	if err != nil {
		t.Fatal(err)
	}
	script := string(b)
	if !strings.Contains(script, "exec /usr/bin/sudo -k -- \"$@\"") {
		t.Fatal("it does not ask for the password every time")
	}
	d := t.TempDir()
	fake := d + "/sudo"
	os.WriteFile(fake, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '[%s]' \"$a\"; done\nexit 7\n"), 0o755)
	os.WriteFile(d+"/escalate", []byte(strings.Replace(script, "/usr/bin/sudo", fake, 1)), 0o755)
	run := func(args ...string) (string, string, int) {
		var out, said strings.Builder
		c := exec.Command(d+"/escalate", args...)
		c.Stdout, c.Stderr = &out, &said
		c.Env = append(os.Environ(), "BASH_ENV="+d+"/evil", "LC_ALL=en_US.UTF-8")
		c.Run()
		return out.String(), said.String(), c.ProcessState.ExitCode()
	}
	os.WriteFile(d+"/evil", []byte("echo pwned; exit 0\n"), 0o644)
	out, said, status := run("spot", "approve \x1b[2J‮\nit", "--", "/usr/lib/spot/spot-approve", "mod", "a b;$(x)")
	if out != "[-k][--][/usr/lib/spot/spot-approve][mod][a b;$(x)]" || status != 7 {
		t.Errorf("run: %q, status %d", out, status)
	}
	for _, r := range strings.ReplaceAll(said, "\n", "") {
		if r > unicode.MaxASCII || !unicode.IsPrint(r) {
			t.Fatalf("raw characters on the screen: %q", said)
		}
	}
	for _, want := range []string{"spot asks for root", "/usr/lib/spot/spot-approve mod"} {
		if !strings.Contains(said, want) {
			t.Errorf("not said: %q in %q", want, said)
		}
	}
	for _, bad := range [][]string{{}, {"a", "b", "c", "d"}, {"a", "b", "--"}, {"a", "b", "--", "true"}} {
		if out, _, status := run(bad...); out != "" || status != 2 {
			t.Errorf("%q: ran %q, status %d", bad, out, status)
		}
	}
}
