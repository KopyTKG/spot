package escalate

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

func fake(t *testing.T) string {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, wasBy := Escalator, By
	t.Cleanup(func() { Escalator, By = was, wasBy })
	Escalator, By = d+"/escalate", rootonly.Check{Owner: os.Getuid(), Top: d}
	os.WriteFile(Escalator, []byte("#!/bin/sh\n"), 0o755)
	return d
}

func TestTheCommandIsSeparateWords(t *testing.T) {
	fake(t)
	c, err := Command("x", "firewall", "delete a rule", "/usr/bin/ufw", "delete", "allow", "22/tcp")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{Escalator, "firewall", "delete a rule", "--", "/usr/bin/ufw", "delete", "allow", "22/tcp"}; c.Path != Escalator || !slices.Equal(c.Args, want) {
		t.Errorf("%q", c.Args)
	}
	if !slices.Contains(c.Env, "PATH="+RootPATH) {
		t.Errorf("the escalator does not get root's PATH: %q", c.Env)
	}
	for _, argv := range [][]string{nil, {"ufw", "reload"}} {
		if _, err := Command("x", "m", "r", argv...); err == nil {
			t.Errorf("%q: passed", argv)
		}
	}
}

func TestOnlyRootsEscalatorIsUsed(t *testing.T) {
	d := fake(t)
	if err := Usable("x"); err != nil {
		t.Fatal(err)
	}
	os.Chmod(d, 0o777)
	if _, err := Command("x", "m", "r", "/bin/true"); err == nil || !strings.Contains(err.Error(), "is not used") {
		t.Errorf("an open folder: %v", err)
	}
	os.Chmod(d, 0o700)
	os.Remove(Escalator)
	err := Usable("a root command of a mod")
	if err == nil || !strings.HasPrefix(err.Error(), "a root command of a mod needs "+Escalator) || !strings.Contains(err.Error(), "sudo install -D -m 755 -o root -g root "+Example) {
		t.Error(err)
	}
}
