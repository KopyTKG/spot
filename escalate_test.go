package main

import (
	"os"
	"strings"
	"testing"

	"gitlab.com/KopyTKG/spot/internal/escalate"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

// fakeEscalator stands in for the user's script: it notes its arguments and
// runs nothing.
func fakeEscalator(t *testing.T) (dir string) {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	was, wasWriter, wasCheck := escalate.Escalator, writer, escalate.By
	t.Cleanup(func() { escalate.Escalator, writer, escalate.By = was, wasWriter, wasCheck })
	escalate.Escalator, writer, escalate.By = d+"/escalate", d+"/spot-approve", rootonly.Check{Owner: os.Getuid(), Top: d}
	for path, text := range map[string]string{
		escalate.Escalator: "#!/bin/sh\nfor a in \"$@\"; do printf '[%s]\\n' \"$a\"; done > " + d + "/args\n",
		writer:             "#!/bin/sh\nexit 1\n",
	} {
		os.WriteFile(path, []byte(text), 0o600)
		os.Chmod(path, 0o755)
	}
	return d
}

func TestTheEscalatorGetsSeparateArguments(t *testing.T) {
	d := fakeEscalator(t)
	if err := escalateWriter("approve the mod m", "mod", "m"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(d + "/args")
	if want := "[spot]\n[approve the mod m]\n[--]\n[" + writer + "]\n[mod]\n[m]\n"; string(got) != want {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestAnEscalatorOthersCouldChangeIsNotRun(t *testing.T) {
	for name, spoil := range map[string]func(d string){
		"writable by others":  func(d string) { os.Chmod(escalate.Escalator, 0o777) },
		"in an open folder":   func(d string) { os.Chmod(d, 0o777) },
		"a link":              func(d string) { os.Rename(escalate.Escalator, d+"/real"); os.Symlink(d+"/real", escalate.Escalator) },
		"not executable":      func(d string) { os.Chmod(escalate.Escalator, 0o644) },
		"someone else's":      func(d string) { escalate.By.Owner++ },
		"no writer":           func(d string) { os.Remove(writer) },
		"a writer to replace": func(d string) { os.Chmod(writer, 0o777) },
	} {
		d := fakeEscalator(t)
		spoil(d)
		if err := escalateWriter("r", "mod", "m"); err == nil {
			t.Errorf("%s: it was run", name)
		}
		if _, err := os.Stat(d + "/args"); err == nil {
			t.Errorf("%s: the escalator ran", name)
		}
	}
}

func TestWithoutOneItSaysHowToSetItUp(t *testing.T) {
	fakeEscalator(t)
	os.Remove(escalate.Escalator)
	err := escalateWriter("r", "mod", "m")
	if err == nil || !strings.Contains(err.Error(), "sudo install") || !strings.Contains(err.Error(), "approving needs") {
		t.Error(err)
	}
}
