package shell

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// Behind a wrapper spot follows, the program is what it starts; the wrapper
// is a program as well (#65).
func TestTheProgramBehindAWrapper(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"bin/tool", "bin/setsid", "bin/uwsm-app"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), []byte("#!/bin/sh\n"), 0o755)
	}
	env := []string{"PATH=" + dir + "/bin", "HOME=" + dir}
	tool, setsid, uwsm := dir+"/bin/tool", dir+"/bin/setsid", dir+"/bin/uwsm-app"
	for line, want := range map[string][]string{
		"tool":                             {tool},
		"setsid -f tool x":                 {setsid, tool},
		"uwsm-app -- setsid -f ~/bin/tool": {uwsm, setsid, tool},
		"uwsm-app -T -- tool":              {uwsm},
		"setsid -f missing":                {setsid},
		"env tool":                         {tool}, // env is not on this PATH
	} {
		if got := Programs(line, env, dir); strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%q: %q, want %q", line, got, want)
		}
	}
	if got, ok := Program("uwsm-app -- tool", env, dir); !ok || got != tool {
		t.Errorf("Program: %q %v", got, ok)
	}
	if got, ok := Program("uwsm-app -T -- tool", env, dir); ok {
		t.Errorf("Program of a line not followed: %q", got)
	}
	if got, ok := FirstWord(`setsid -f "$HOME/my x" a`); !ok || got != "$HOME/my x" {
		t.Errorf("FirstWord: %q %v", got, ok)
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
	if err != nil || c.Dir != "/" || c.Env[0] != "A=1" || c.Args[0] != "/usr/bin/sh" || c.Args[2] != "true" {
		t.Fatalf("%v %v", c, err)
	}
}

// chdir is a program to sh, and what may not be run by whoever runs spot is
// passed over, as sh passes it over.
func TestProgramIsWhatShWouldRun(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(dir+"/chdir", []byte("#!/bin/sh\n"), 0o755)
	os.MkdirAll(dir+"/a", 0o755)
	os.MkdirAll(dir+"/b", 0o755)
	os.WriteFile(dir+"/a/x", []byte("#!/bin/sh\n"), 0o611) // others may run it, not its owner
	os.WriteFile(dir+"/b/x", []byte("#!/bin/sh\n"), 0o700)
	env := []string{"PATH=" + dir + "/a:" + dir + "/b:" + dir}
	if got, ok := Program("chdir /", env, "/"); !ok || got != dir+"/chdir" {
		t.Errorf("chdir: %q %v", got, ok)
	}
	if os.Getuid() != 0 {
		if got, ok := Program("x", env, "/"); !ok || got != dir+"/b/x" {
			t.Errorf("x: %q %v", got, ok)
		}
	}
}

// What a line runs inside it is checked as the line is.
func TestTheLinesInsideAreCheckedToo(t *testing.T) {
	var seen string
	c, err := Command(nil, refuseAll{&seen}, "xdg-terminal-exec sh -c 'bin/x'", nil, "/", "bin/x")
	if c != nil || !IsRefused(err) {
		t.Fatalf("%v %v", c, err)
	}
	var lines []string
	c, err = Command(nil, record{&lines}, "wrap", nil, "/", "one", "two")
	if c == nil || err != nil || strings.Join(lines, ",") != "wrap,one,two" {
		t.Errorf("%q %v", lines, err)
	}
}

type record struct{ lines *[]string }

func (r record) Command(line string, env []string, dir string) error {
	*r.lines = append(*r.lines, line)
	return nil
}
