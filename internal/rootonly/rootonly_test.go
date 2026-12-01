package rootonly

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOnlyTheOwnerCanHavePutItThere(t *testing.T) {
	make := func() (string, string, Check) {
		d := t.TempDir()
		os.Chmod(d, 0o700)
		if err := os.MkdirAll(d+"/a/b", 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(d+"/a/b/f", []byte("x"), 0o644)
		os.Chmod(d+"/a/b/f", 0o755)
		return d, d + "/a/b/f", Check{Owner: os.Getuid(), Top: d}
	}
	if _, f, c := make(); c.Program(f) != nil {
		t.Fatal("a good one is refused:", c.Program(f))
	}
	for name, spoil := range map[string]func(d, f string) string{
		"writable by the group":   func(d, f string) string { os.Chmod(f, 0o775); return f },
		"writable by anyone":      func(d, f string) string { os.Chmod(f, 0o757); return f },
		"its folder":              func(d, f string) string { os.Chmod(d+"/a/b", 0o775); return f },
		"a folder further up":     func(d, f string) string { os.Chmod(d+"/a", 0o757); return f },
		"a sticky open folder":    func(d, f string) string { os.Chmod(d+"/a", 0o777|os.ModeSticky); return f },
		"the top folder":          func(d, f string) string { os.Chmod(d, 0o777); return f },
		"a link to a good file":   func(d, f string) string { os.Symlink(f, d+"/l"); return d + "/l" },
		"a linked folder":         func(d, f string) string { os.Symlink(d+"/a", d+"/l"); return d + "/l/b/f" },
		"a folder":                func(d, f string) string { return d + "/a/b" },
		"a pipe":                  func(d, f string) string { syscall.Mkfifo(d+"/p", 0o700); return d + "/p" },
		"not executable":          func(d, f string) string { os.Chmod(f, 0o644); return f },
		"set-uid":                 func(d, f string) string { os.Chmod(f, 0o755|os.ModeSetuid); return f },
		"a relative path":         func(d, f string) string { return "a/b/f" },
		"dots in the path":        func(d, f string) string { return d + "/a/../a/b/f" },
		"outside the top":         func(d, f string) string { return "/usr/bin/true" },
		"under a file, not there": func(d, f string) string { return f + "/x" },
	} {
		d, f, c := make()
		if err := c.Program(spoil(d, f)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestSomeoneElsesCountsForNothing(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(d+"/f", nil, 0o600)
	if err := (Check{Owner: os.Getuid() + 1, Top: d}).File(d + "/f"); err == nil {
		t.Error("a file of another user was accepted")
	}
	if os.Getuid() != 0 {
		if err := (Check{}).File(filepath.Join(d, "f")); err == nil {
			t.Error("a file of yours passes for root's")
		}
	}
	if err := (Check{}).File("/etc/spot-is-not-here"); !errors.Is(err, fs.ErrNotExist) {
		t.Error("not there:", err)
	}
	if err := (Check{}).Program("/usr/bin/env"); err != nil {
		t.Log("a program of the system, which a container may own differently:", err)
	}
}
