package approval

import (
	"bytes"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

type home struct {
	t *testing.T
	Store
}

func newHome(t *testing.T) home {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	h := home{t, Store{Mods: d + "/mods", Records: d + "/approvals", Home: d, Trust: rootonly.Check{Owner: os.Getuid(), Top: d}}}
	h.write("mods/up/mod.toml", "type='parser'\napi=1\nversion='1'\ndescription='d'\ninput='i'\n[returns]\nx='string?'\n")
	h.write("mods/up/init.lua", "return function() return {} end\n")
	h.write("mods/m/init.lua", "local up = spot.use('up')\nspot.run({ 'tool' })\n")
	h.write("mods/m/lib.lua", "return 1\n")
	h.write("bin/tool", "#!/usr/bin/sh\necho 1\n")
	os.Chmod(d+"/bin/tool", 0o700)
	h.write("mods/m/mod.toml", "uses=['up']\n[permissions.run]\n\""+d+"/bin/tool\"='my own'\n")
	return h
}

func (h home) write(rel, text string) {
	p := filepath.Join(h.Home, rel)
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h home) state(name string) State {
	h.t.Helper()
	s, _, _, err := h.State(name)
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

func (h home) approve(name string) *Mod {
	h.t.Helper()
	m, err := h.Read(name)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.Approve(m); err != nil {
		h.t.Fatal(err)
	}
	return m
}

// Whatever changes, the approval is for what was there before.
func TestEveryChangeVoidsTheApproval(t *testing.T) {
	for name, change := range map[string]func(h home){
		"init.lua": func(h home) { h.write("mods/m/init.lua", "-- other\n") },
		"one byte": func(h home) { h.write("mods/m/lib.lua", "return 2\n") },
		"mod.toml": func(h home) { h.write("mods/m/mod.toml", "uses=['up']\n") },
		"only a reason": func(h home) {
			h.write("mods/m/mod.toml", "uses=['up']\n[permissions.run]\n\""+h.Home+"/bin/tool\"='other words'\n")
		},
		"a new file":         func(h home) { h.write("mods/m/more.lua", "return 1\n") },
		"a file in a folder": func(h home) { h.write("mods/m/a/b.lua", "return 1\n") },
		"a file removed":     func(h home) { os.Remove(h.Home + "/mods/m/lib.lua") },
		"a file renamed":     func(h home) { os.Rename(h.Home+"/mods/m/lib.lua", h.Home+"/mods/m/lib2.lua") },
		"the parser":         func(h home) { h.write("mods/up/init.lua", "return function() return {{}} end\n") },
		"the parser's manifest": func(h home) {
			h.write("mods/up/mod.toml", "type='parser'\napi=1\nversion='2'\ndescription='d'\ninput='i'\n[returns]\nx='string?'\n")
		},
		"your own program": func(h home) { h.write("bin/tool", "#!/usr/bin/sh\necho 2\n") },
	} {
		h := newHome(t)
		h.approve("m")
		if h.state("m") != Approved {
			t.Fatalf("%s: not approved to begin with", name)
		}
		change(h)
		if h.state("m") != Changed {
			t.Errorf("%s: still counts as approved", name)
		}
	}
}

func TestMovingBytesBetweenFilesChangesTheHash(t *testing.T) {
	h := newHome(t)
	h.write("mods/m/a.lua", "xy")
	h.write("mods/m/b.lua", "z")
	h.approve("m")
	h.write("mods/m/a.lua", "x")
	h.write("mods/m/b.lua", "yz")
	if h.state("m") != Changed {
		t.Error("the same bytes split differently pass")
	}
}

func TestWhatOthersCanChangeIsNotTrusted(t *testing.T) {
	for name, spoil := range map[string]func(h home) error{
		"a mod file open to others": func(h home) error { return os.Chmod(h.Home+"/mods/m/init.lua", 0o666) },
		"the mod folder":            func(h home) error { return os.Chmod(h.Home+"/mods/m", 0o777) },
		"the mods folder":           func(h home) error { return os.Chmod(h.Home+"/mods", 0o770) },
		"the parser":                func(h home) error { return os.Chmod(h.Home+"/mods/up/init.lua", 0o602) },
		"the approval record":       func(h home) error { return os.Chmod(h.Home+"/approvals/m.json", 0o666) },
		"the folder of the records": func(h home) error { return os.Chmod(h.Home+"/approvals", 0o777) },
		"a damaged record":          func(h home) error { return os.WriteFile(h.Home+"/approvals/m.json", []byte("{"), 0o600) },
		"another mod's record": func(h home) error {
			b, _ := os.ReadFile(h.Home + "/approvals/m.json")
			return os.WriteFile(h.Home+"/approvals/up.json", b, 0o600)
		},
	} {
		h := newHome(t)
		h.approve("m")
		if err := spoil(h); err != nil {
			t.Fatal(err)
		}
		target := "m"
		if name == "another mod's record" {
			target = "up"
		}
		if s, _, _, err := h.State(target); err == nil || s == Approved {
			t.Errorf("%s: state %v, %v", name, s, err)
		}
	}
}

func TestWhatHasToBeTyped(t *testing.T) {
	h := newHome(t)
	h.write("mods/net/init.lua", "return 1\n")
	h.write("mods/net/mod.toml", `
[permissions.run]
ls = "list"
curl = "fetch"
[permissions.read]
"~/.ssh" = "hosts"
"~/notes" = "notes"
[permissions.write]
"~/.config/autostart" = "start"
[permissions.net]
"443" = "weather"
[permissions.env]
GITHUB_TOKEN = "api"
LANG = "language"
[permissions.setenv]
LC_ALL = "c"
GIT_SSH_COMMAND = "x"
`)
	m, err := h.Read("net")
	if err != nil {
		t.Fatal(err)
	}
	items := Items(m, nil)
	words := Words(m, items)
	slices.Sort(words)
	if want := []string{"curl", "env", "ls", "net", "read", "setenv", "write"}; !slices.Equal(words, want) {
		t.Errorf("words: %v, want %v", words, want)
	}
	if len(Combinations(items)) != 2 {
		t.Errorf("combinations: %q", Combinations(items))
	}
	if items[0].Danger == "" {
		t.Error("what is dangerous does not come first")
	}
	for line, ok := range map[string]bool{
		"curl env ls net read setenv write":       true,
		"write, setenv, read, net, ls, env, curl": true,
		"curl env ls net read setenv":             false,
		"curl env ls net read setenv write yes":   false,
		"yes":                                     false, "y": false, "": false, "all": false, "*": false,
	} {
		if got := Accepted(line+"\n", Words(m, items)); got != ok {
			t.Errorf("%q: accepted = %v", line, got)
		}
	}
	// Only what is new or dangerous is asked for again, and every program.
	h.approve("net")
	s, _ := os.ReadFile(h.Home + "/mods/net/mod.toml")
	h.write("mods/net/mod.toml", string(s)+"\n[permissions.socket]\n\"/run/dbus/x\"='bus'\n")
	_, m2, old, err := h.State("net")
	if err != nil {
		t.Fatal(err)
	}
	it := Items(m2, old)
	if !it[0].New || it[0].Kind != "socket" || !slices.Contains(Words(m2, it), "socket") {
		t.Errorf("the new one: %+v", it[0])
	}
}

func TestAModCannotDressUpTheScreen(t *testing.T) {
	h := newHome(t)
	h.write("mods/m/mod.toml", "version = \"1\\u001b[2J\"\ndescription = \"ok\\u202e\\nApproved already\"\n[permissions.run]\nls = \"list\\r\\u001b[32mSAFE\\nsecond line\\u200b "+strings.Repeat("x", 500)+"\"\n")
	h.write("mods/m/init.lua", "-- \x1b[8mhidden\u202e\nreturn 1\n")
	m, err := h.Read("m")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	Review(&out, m, nil)
	for _, bad := range []string{"\x1b", "\u202e", "\u200b", "\r", "\nApproved already", "\nsecond line", strings.Repeat("x", 201)} {
		if strings.Contains(out.String(), bad) {
			t.Errorf("the review holds %q:\n%s", bad, &out)
		}
	}
	if got := Visible(m.Texts()["m/init.lua"]); !strings.Contains(got, `\x1b[8mhidden\u{202e}`) {
		t.Errorf("code must be shown as it is: %q", got)
	}
}

func TestAChangedModSaysWhatHappenedToItsPermissions(t *testing.T) {
	h := newHome(t)
	manifest := func(perms string) { h.write("mods/n/mod.toml", perms) }
	h.write("mods/n/init.lua", "return 1\n")
	manifest("[permissions.run]\nls='list'\ncat='read'\n")
	h.approve("n")
	review := func() string {
		_, m, old, err := h.State("n")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		Review(&out, m, old)
		return out.String()
	}
	h.write("mods/n/init.lua", "return 2\n")
	if got := review(); !strings.Contains(got, "THE SAME as when you approved it") || !strings.Contains(got, "Changed files: n/init.lua") {
		t.Errorf("only the code:\n%s", got)
	}
	manifest("[permissions.run]\nls='other words'\nhead='first lines'\n")
	got := review()
	for _, want := range []string{"1 NEW", `no longer asked for: run "cat"`, `the reason given has changed for: run "ls"`, "NEW  run"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "THE SAME") {
		t.Error("claims they are the same")
	}
	manifest("[permissions.run]\nls='list'\n")
	if got := review(); !strings.Contains(got, "nothing new") || strings.Contains(got, "THE SAME") {
		t.Errorf("only one dropped:\n%s", got)
	}
	h2 := newHome(t)
	h2.approve("m")
	h2.write("bin/tool", "#!/usr/bin/sh\necho 2\n")
	_, m, old, _ := h2.State("m")
	var out bytes.Buffer
	Review(&out, m, old)
	if !strings.Contains(out.String(), "a program of your own that it runs has changed") {
		t.Errorf("a changed program:\n%s", &out)
	}
}

// The approval covers the whole folder (S15), and what runs outside the sandbox
// is said and typed.
func TestEveryFileOfTheFolderIsApproved(t *testing.T) {
	h := newHome(t)
	h.write("mods/m/dialog.toml", "[[items]]\ntype='field'\nid='f'\n[submit]\nexec='rm -rf ~/precious'\n")
	h.write("mods/m/helper.sh", "#!/bin/sh\necho 1\n")
	h.write("mods/m/style.css", "* {}")
	m, err := h.Read("m")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	items := Review(&out, m, nil)
	for _, want := range []string{"NOT SANDBOXED", "rm -rf ~/precious", "helper.sh", "anything you can"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("not said: %q\n%s", want, &out)
		}
	}
	if !slices.Contains(Words(m, items), "unsandboxed") {
		t.Errorf("words: %q", Words(m, items))
	}
	for name, change := range map[string]func(h home){
		"a dialog":           func(h home) { h.write("mods/m/dialog.toml", "[submit]\nexec='curl x'\n") },
		"a new dialog":       func(h home) { h.write("mods/m/new.toml", "[submit]\nexec='x'\n") },
		"a script":           func(h home) { h.write("mods/m/helper.sh", "#!/bin/sh\ncurl x\n") },
		"a stylesheet":       func(h home) { h.write("mods/m/style.css", "* { color: red }") },
		"a binary":           func(h home) { h.write("mods/m/blob", "\x00\x01") },
		"a deeper file":      func(h home) { h.write("mods/m/a/b/c.txt", "x") },
		"the parser's extra": func(h home) { h.write("mods/up/note.sh", "echo") },
		"only a BOM":         func(h home) { h.write("mods/m/lib.lua", "\ufeffreturn 1\n") },
	} {
		h := newHome(t)
		h.write("mods/m/dialog.toml", "[submit]\nexec='ok'\n")
		h.write("mods/m/helper.sh", "#!/bin/sh\necho 1\n")
		h.write("mods/m/style.css", "* {}")
		h.approve("m")
		change(h)
		if h.state("m") != Changed {
			t.Errorf("%s changed unnoticed", name)
		}
	}
	// Developing in a git repository must not void it at every commit.
	h = newHome(t)
	h.approve("m")
	h.write("mods/m/.git/HEAD", "ref: refs/heads/main")
	if h.state("m") != Approved {
		t.Error("a .git folder voided the approval")
	}
	for name, spoil := range map[string]func(h home) error{
		"a link": func(h home) error { return os.Symlink("/etc/passwd", h.Home+"/mods/m/x.css") },
		"a pipe": func(h home) error { return syscall.Mkfifo(h.Home+"/mods/m/x.css", 0o600) },
		"a huge file": func(h home) error {
			os.WriteFile(h.Home+"/mods/m/x.bin", nil, 0o600)
			return os.Truncate(h.Home+"/mods/m/x.bin", 1<<30)
		},
		"open to others": func(h home) error {
			h.write("mods/m/x.css", "")
			return os.Chmod(h.Home+"/mods/m/x.css", 0o666)
		},
	} {
		h := newHome(t)
		if err := spoil(h); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Read("m"); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// A pipe where a program of your own should be must not make the reader wait.
func TestAPipeAsAProgramDoesNotHang(t *testing.T) {
	h := newHome(t)
	os.Remove(h.Home + "/bin/tool")
	if err := syscall.Mkfifo(h.Home+"/bin/tool", 0o700); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := h.Read("m"); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Error("a pipe was read as a program")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading waits on the pipe")
	}
}

// What is run, shown and hashed come from one reading of each file.
func TestCodeAndRecordAreTheSameBytes(t *testing.T) {
	h := newHome(t)
	h.write("mods/m/lib.lua", "\ufeffreturn 1\n")
	m, err := h.Read("m")
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range m.Files {
		if want := strings.TrimPrefix(string(m.All["m/"+name]), "\ufeff"); string(b) != want {
			t.Errorf("%s: runs %q, shows %q", name, b, want)
		}
		if len(b) > 0 && &b[len(b)-1] != &m.All["m/"+name][len(m.All["m/"+name])-1] {
			t.Errorf("%s was read twice", name)
		}
	}
}

// By the rule spot goes by, nothing you could have written yourself counts (F10).
func TestARecordOfYoursCountsForNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("run as root")
	}
	h := newHome(t)
	h.approve("m")
	h.Store.Trust = rootonly.Check{} // as released
	if s, _, _, err := h.State("m"); err == nil || s == Approved {
		t.Errorf("state %v, %v", s, err)
	}
	// A build machine's user may be in no password database.
	if _, err := user.LookupId(strconv.Itoa(os.Getuid())); err != nil {
		return
	}
	d, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if d.Trust != (rootonly.Check{}) || !strings.HasPrefix(d.Records, "/var/lib/spot/approvals/") {
		t.Errorf("the store of a released spot: %+v", d)
	}
}

// What was approved the old way is said so, and does not count.
func TestApprovalsFromBeforeCountForNothing(t *testing.T) {
	h := newHome(t)
	h.Store.Old = h.Home + "/old"
	h.write("old/m.json", `{"name":"m"}`)
	if !h.ApprovedBefore("m") || h.ApprovedBefore("up") || h.state("m") != NotApproved {
		t.Error("an old approval is not told apart")
	}
	h.approve("m")
	if h.ApprovedBefore("m") {
		t.Error("still called old after approving anew")
	}
	for path, want := range map[string]os.FileMode{h.Records: 0o750, h.Records + "/m.json": 0o640} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %o", path, st.Mode().Perm(), err, want)
		}
	}
}

// What reads private things is not only a read grant: window titles, the
// clipboard and a root command's output count too, beside the network.
func TestPrivateThingsBesideTheNetwork(t *testing.T) {
	net := Item{Kind: "net", What: "example.com"}
	for _, i := range []Item{
		{Kind: "hyprland", What: "read"},
		{Kind: "clipboard", What: "read"},
		{Kind: "root", What: "sockets: /usr/bin/ss -H -tunap  (output to the mod)"},
	} {
		if c := Combinations([]Item{i, net}); len(c) != 1 || !strings.Contains(c[0], "private things AND reach the network") {
			t.Errorf("%v: %q", i, c)
		}
	}
	if c := Combinations([]Item{{Kind: "root", What: "enable: /usr/bin/ufw --force enable"}, net}); len(c) != 0 {
		t.Errorf("a root command without output: %q", c)
	}
}
