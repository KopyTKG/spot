package modtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sizing = `
[permissions.size]
"~/sized" = "count it"
[permissions.write]
"~/writable" = "w"
[permissions.read]
"~/writable/held/inner" = "a read grant inside the write grant"
`

const sizingLua = `
spot.on("size", function(a)
  local u, e = spot.size(a[1])
  if not u then return "error: " .. e end
  return u
end)
spot.on("remove", function(a) local ok, e = spot.remove(a[1]) if ok == nil then return "error: " .. e end return ok end)
spot.on("read", function(a) local s, e = spot.read(a[1]) return s or ("error: " .. e) end)
spot.on("list", function(a) local t, e = spot.list(a[1]) return t or ("error: " .. e) end)
`

type sizeResult struct {
	Bytes   float64 `json:"bytes"`
	Entries []struct {
		Name  string  `json:"name"`
		Bytes float64 `json:"bytes"`
		Dir   bool    `json:"dir"`
	} `json:"entries"`
	Unreadable float64 `json:"unreadable"`
	Left       float64 `json:"left"`
}

func TestSize(t *testing.T) {
	w := newWorld(t)
	d := w.dir
	big := strings.Repeat("x", 300_000)
	w.file("writable/held/inner/f", "f")
	w.file("sized/big/a", big)
	w.file("sized/big/deep/b", big)
	w.file("sized/small", "s")
	os.Link(d+"/sized/big/a", d+"/sized/big/a-again") // one file, two names: counted once
	os.Symlink(d+"/outside", d+"/sized/out")          // a link: its own size, not where it leads
	w.file("outside/huge", strings.Repeat("y", 900_000))
	os.MkdirAll(d+"/sized/locked", 0o700)
	w.file("sized/locked/z", big)
	os.Chmod(d+"/sized/locked", 0)
	t.Cleanup(func() { os.Chmod(d+"/sized/locked", 0o700) })
	l := w.must(sizing, sizingLua)

	got, err := l.call("size", "~/sized")
	if err != nil {
		t.Fatal(err)
	}
	var u sizeResult
	if err := json.Unmarshal([]byte(got), &u); err != nil {
		t.Fatalf("%s: %v", got, err)
	}
	if len(u.Entries) < 4 || u.Entries[0].Name != "big" || !u.Entries[0].Dir {
		t.Fatalf("the biggest first: %s", got)
	}
	// Two files of 300 KB, the hard link once: about 600 KB, not 900.
	if b := u.Entries[0].Bytes; b < 590_000 || b > 700_000 {
		t.Errorf("big: %v bytes; want about 600 KB", b)
	}
	if u.Bytes < u.Entries[0].Bytes || u.Bytes > 800_000 {
		t.Errorf("total %v: the link out must not count what it leads to", u.Bytes)
	}
	if u.Unreadable != 1 {
		t.Errorf("unreadable %v, want the locked folder", u.Unreadable)
	}
	// Counting is no reading: the kernel lists, it does not open a file.
	l.expect("read in a sized folder", "read", "!no permission", "~/sized/small")
	l.expect("list it with spot.list", "list", "!no permission", "~/sized")
	l.expect("size outside", "size", "!no permission", "~/outside")
	l.expect("size through the link", "size", "!no permission", "~/sized/out")
	l.expect("size by dots", "size", "!no permission", "~/sized/../outside")
	l.expect("a file", "size", `"error: not a folder"`, "~/sized/small")
	if got, err := l.call("size", "~/sized/big"); err != nil || !strings.Contains(got, `"name":"deep"`) {
		t.Errorf("a folder below: %s, %v", got, err)
	}
}

func TestRemove(t *testing.T) {
	w := newWorld(t)
	d := w.dir
	w.file("writable/pkg/src/a.c", "int main;")
	w.file("writable/pkg/src/deep/deeper/b", "b")
	w.file("writable/keep.json", "{}")
	w.file("writable/one", "1")
	w.file("sized/x", "x")
	w.file("writable/held/inner/f", "f")
	os.Symlink(d+"/outside", d+"/writable/pkg/out")      // a link inside: removed, not followed
	os.Symlink(d+"/outside", d+"/writable/linked")       // a link itself
	os.Link(d+"/outside/secret", d+"/writable/pkg/hard") // a second name: only the name goes
	l := w.must(sizing, sizingLua)

	l.expect("a file", "remove", `true`, "~/writable/one")
	l.expect("nothing there", "remove", `false`, "~/writable/one")
	l.expect("a folder and all in it", "remove", `true`, "~/writable/pkg")
	if _, err := os.Stat(d + "/writable/pkg"); !os.IsNotExist(err) {
		t.Errorf("pkg is still there: %v", err)
	}
	if b, err := os.ReadFile(d + "/outside/secret"); err != nil || string(b) != "SECRET" {
		t.Errorf("what the links led to: %q, %v", b, err)
	}
	l.expect("a link", "remove", `true`, "~/writable/linked")
	if _, err := os.Stat(d + "/outside"); err != nil {
		t.Errorf("the folder the link led to: %v", err)
	}
	if _, err := os.Stat(d + "/writable/keep.json"); err != nil {
		t.Errorf("what was not named: %v", err)
	}
	l.expect("the granted folder itself", "remove", "!no permission", "~/writable")
	l.expect("its parent", "remove", "!no permission", "~")
	l.expect("outside", "remove", "!no permission", "~/outside/secret")
	l.expect("by dots", "remove", "!no permission", "~/writable/../outside")
	l.expect("where it may only count", "remove", "!no permission", "~/sized")
	l.expect("a folder another grant holds", "remove", "!no permission", "~/writable/held/inner")
	l.expect("one that holds it", "remove", "!no permission", "~/writable/held")
	if _, err := os.Stat(d + "/writable/held/inner/f"); err != nil {
		t.Errorf("the held folder: %v", err)
	}
	os.Symlink(d+"/outside", d+"/writable/again")
	l.expect("into a linked folder", "remove", "!no permission", "~/writable/again/secret")
	if _, err := os.Stat(filepath.Join(d, "outside/secret")); err != nil {
		t.Errorf("outside: %v", err)
	}
}
