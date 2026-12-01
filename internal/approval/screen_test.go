package approval

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"
)

// One byte that is no text must not take the rest of a file out of sight.
func TestAStrayByteHidesNothing(t *testing.T) {
	for _, odd := range []string{"\xff", "\x00"} {
		h := newHome(t)
		h.write("mods/m/lib.lua", "-- "+odd+"\nreturn 'IN-SIGHT'\n")
		h.write("mods/m/d.toml", "# "+odd+"\n[submit]\nexec='ALSO-IN-SIGHT'\n")
		h.write("mods/m/s.sh", "#!/bin/sh\n# "+odd+"\necho THIS-TOO\n")
		h.write("mods/m/blob", "\x00\x01")
		m, err := h.Read("m")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		WriteCode(&out, m)
		for _, want := range []string{"IN-SIGHT", "ALSO-IN-SIGHT", "THIS-TOO", "(not text: 2 bytes"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%q: not shown: %s\n%s", odd, want, &out)
			}
		}
		h.approve("m")
		h.write("mods/m/lib.lua", "-- "+odd+"\nreturn 'CHANGED-LINE'\n")
		_, now, old, err := h.State("m")
		if err != nil {
			t.Fatal(err)
		}
		out.Reset()
		WriteDiff(&out, now, old)
		if !strings.Contains(out.String(), "CHANGED-LINE") {
			t.Errorf("%q: the change is not shown:\n%s", odd, &out)
		}
	}
}

func TestNoChangedLineIsLeftOut(t *testing.T) {
	var long []string
	for i := range 20000 {
		long = append(long, fmt.Sprintf("-- %d", i))
	}
	old := strings.Join(long, "\n")
	one := append(append(append([]string{}, long[:15000]...), "ADDED"), long[15000:]...)
	if got := Diff(old, strings.Join(one, "\n")); len(got) != 1 || got[0] != "+15001  ADDED" {
		t.Errorf("one line in a long file: %q", got)
	}
	// Changed at both ends, so that there is too much to match line by line.
	both := append([]string{"FIRST"}, long...)
	both = append(both[:10000], append([]string{"MIDDLE"}, both[10000:]...)...)
	both = append(both, "LAST")
	got := strings.Join(Diff(old, strings.Join(both, "\n")), "\n")
	for _, want := range []string{"  FIRST", "  MIDDLE", "  LAST"} {
		if !strings.Contains(got, want) {
			t.Errorf("left out: %q", want)
		}
	}
	for _, c := range [][2]string{{"", "a"}, {"a", ""}, {"a\na", "a"}, {"a\nb\na", "a\na"}, {"x", "x"}} {
		d := Diff(c[0], c[1])
		if (c[0] == c[1]) != (len(d) == 0) {
			t.Errorf("%q: %q", c, d)
		}
	}
}

func TestAPermissionsNameCannotDriveTheTerminal(t *testing.T) {
	h := newHome(t)
	for _, name := range []string{`z\u001b[2J`, `a\nb`, `a‮b`} {
		h.write("mods/m/mod.toml", "[permissions.run]\n\""+name+"\"='why'\n")
		if _, err := h.Read("m"); err == nil || strings.ContainsAny(err.Error(), "\x1b‮\n") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A dialog's own keys under launch are the file's to choose.
func TestABundledDialogCannotWriteLines(t *testing.T) {
	h := newHome(t)
	h.write("mods/m/d.toml", "[launch]\n\"x\\nFORGED\\u001b[2J\" = 'run'\n")
	m, err := h.Read("m")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Review(&out, m, nil)
	if strings.Contains(out.String(), "\nFORGED") || strings.ContainsRune(out.String(), '\x1b') {
		t.Errorf("%q", out.String())
	}
}

func TestRecordsThatCouldNotCountAreSaidFirst(t *testing.T) {
	h := newHome(t)
	h.Store.Records = h.Home + "/var/approvals/1"
	if err := h.Usable(); err != nil {
		t.Fatal("nothing there yet:", err)
	}
	if err := os.MkdirAll(h.Records, 0o700); err != nil {
		t.Fatal(err)
	}
	set := func(mode os.FileMode) {
		os.Chmod(h.Home+"/var", mode)
		os.Chmod(h.Home+"/var/approvals", 0o755)
	}
	set(0o755)
	if err := h.Usable(); err != nil {
		t.Error("as they should be:", err)
	}
	for mode, want := range map[os.FileMode]string{0o700: "chmod 755", 0o777: "chmod go-w"} {
		set(mode)
		if err := h.Usable(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%o: %v", mode, err)
		}
	}
	set(0o755)
	h.Store.Trust.Owner++
	if h.Usable() == nil {
		t.Error("another's folders pass")
	}
}
