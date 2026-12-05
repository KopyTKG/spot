package shell

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFirstWord(t *testing.T) {
	for line, want := range map[string]string{
		"foo":                               "foo",
		"  foo --bar":                       "foo",
		"bin/x arg":                         "bin/x",
		"/usr/bin/x;y":                      "/usr/bin/x",
		"x|y":                               "x",
		"x>out":                             "x",
		"x&":                                "x",
		"~/bin/x":                           "~/bin/x",
		"$SPOT_CONFIG_DIR/quick.sh state":   "$SPOT_CONFIG_DIR/quick.sh",
		"${SPOT_CONFIG_DIR}/quick.sh":       "${SPOT_CONFIG_DIR}/quick.sh",
		`"$SPOT_CONFIG_DIR/quick.sh" state`: "$SPOT_CONFIG_DIR/quick.sh",
		`"$HOME/my scripts/x" a`:            "$HOME/my scripts/x",
		`"${HOME}/x"`:                       "${HOME}/x",
		`'/opt/my tools/x' a`:               "/opt/my tools/x",
		"\nfoo":                             "foo",
		"notify-send.sh":                    "notify-send.sh",
	} {
		if got, ok := FirstWord(line); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", line, got, ok, want)
		}
	}
	// Anything else counts as not covered.
	for _, line := range []string{
		"", "  ", "VAR=x foo", "exec foo", "(foo)", "{ foo; }", "! foo", ". ./lib.sh", "source x",
		"echo hi", "if true; then x; fi", `"foo"bar`, `foo"bar"`, `f\oo`, "$(which foo)", "`foo`",
		"$1/x", "$X$Y", "*.sh", "x?", "[x]", "#x", ">out foo", `"$OTHER/x"`, `"$HOME"`, `"$HOME/$X"`,
		`'$HOME/x'`, `'~/x'`, `"~/x"`, `'a\b'`, `"unclosed`, "${X", "~user/x",
	} {
		if got, ok := FirstWord(line); ok {
			t.Errorf("%q: %q counts as a plain word", line, got)
		}
	}
}

func TestProgramIsFoundAsTheShellWould(t *testing.T) {
	dir := t.TempDir()
	write := func(rel string, mode os.FileMode) string {
		p := filepath.Join(dir, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := write("a/tool", 0o755)
	write("b/tool", 0o755)
	write("c/plain", 0o644) // not to be run: sh goes on looking
	cplain := write("d/plain", 0o755)
	spaced := write("my dir/x", 0o755)
	env := []string{"PATH=" + dir + "/c:" + dir + "/a:" + dir + "/b:" + dir + "/d", "HOME=" + dir, "SPOT_CONFIG_DIR=" + dir + "/a", "SPACED=" + dir + "/my dir"}
	for line, want := range map[string]string{
		"tool x":                        a,
		"plain":                         cplain,
		"$SPOT_CONFIG_DIR/tool":         a,
		"${SPOT_CONFIG_DIR}/tool":       a,
		"~/a/tool":                      a,
		"./a/tool":                      a, // against dir
		"a/../a/tool":                   a,
		dir + "/a/tool":                 a,
		`"$HOME/my dir/x"`:              spaced,
		`'` + dir + `/my dir/x' --flag`: spaced,
	} {
		if got, ok := Program(line, env, dir); !ok || filepath.Clean(got) != want {
			t.Errorf("%q: %q %v, want %q", line, got, ok, want)
		}
	}
	for _, line := range []string{
		"missing", "./missing", "$SPACED/x", // split by sh
		"$UNSET/tool", "echo", "VAR=1 tool",
	} {
		if got, ok := Program(line, env, dir); ok {
			t.Errorf("%q: found %q", line, got)
		}
	}
	// No PATH at all is sh's own; an empty entry is the folder.
	if got, ok := Program("tool", []string{"PATH=:/nowhere"}, dir+"/a"); !ok || got != a {
		t.Errorf("empty PATH entry: %q %v", got, ok)
	}
}

type refuseAll struct{ seen *string }

func (r refuseAll) Command(line string, env []string, dir string) error {
	*r.seen = line
	return errors.New("no")
}

func TestARefusedLineMakesNoCommand(t *testing.T) {
	var seen string
	c, err := Command(nil, refuseAll{&seen}, "touch x", nil, t.TempDir())
	if c != nil || !IsRefused(err) || seen != "touch x" {
		t.Fatalf("%v %v %q", c, err, seen)
	}
	c, err = Command(nil, nil, "true", []string{"A=1"}, "/")
	if err != nil || c.Dir != "/" || c.Env[0] != "A=1" || c.Args[0] != "sh" || c.Args[2] != "true" {
		t.Fatalf("%v %v", c, err)
	}
}
