package manage

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gitlab.com/KopyTKG/spot/internal/approval"
	"gitlab.com/KopyTKG/spot/internal/modd"
	"gitlab.com/KopyTKG/spot/internal/rootonly"
)

type home struct {
	t *testing.T
	approval.Store
}

func newHome(t *testing.T) home {
	d := t.TempDir()
	os.Chmod(d, 0o700)
	return home{t, approval.Store{Mods: d + "/mods", Records: d + "/approvals", Home: d, Config: d + "/config", Dir: d + "/state",
		Trust: rootonly.Check{Owner: os.Getuid(), Top: d}}}
}

func (h home) write(rel, text string) {
	h.t.Helper()
	path := filepath.Join(h.Home, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h home) mod(name, description string) {
	h.write("mods/"+name+"/mod.toml", "description = '"+description+"'\n")
	h.write("mods/"+name+"/init.lua", "local x = 1\n")
}

func (h home) approve(name string) {
	h.t.Helper()
	m, err := h.Read(name)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.Approve(m); err != nil {
		h.t.Fatal(err)
	}
}

func page(ps []Page, title string) *Page {
	for i := range ps {
		if ps[i].Title == title {
			return &ps[i]
		}
	}
	return nil
}

func titles(ps []Page) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Title)
	}
	return strings.Join(out, " | ")
}

func TestModsAreWhatSpotModsKnows(t *testing.T) {
	h := newHome(t)
	h.mod("ok", "fine")
	h.mod("ch", "changes")
	h.mod("fresh", "evil\u202Etxt.exe")
	h.mod("Bad Name", "x")
	h.write("mods/.hidden/init.lua", "")
	h.write("mods/a-file", "")
	h.approve("ok")
	h.approve("ch")
	h.write("mods/ch/init.lua", "local x = 2\n")
	h.write("state/logs/ok.log", "said \x1b[2J something\n")

	mods, err := Mods(h.Store, map[string]modd.Status{"ok": {Name: "ok", Running: true}, "ch": {Name: "ch", Error: "boom", Since: "12:00", Count: 3, Fault: "the mod"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range mods {
		got = append(got, m.Name+": "+m.Said+m.Now)
	}
	want := []string{
		"Bad Name: ",
		"ch: CHANGED since it was approved: will not run, FAILING since 12:00, 3 times, fault of the mod: boom",
		"fresh: not approved: will not run",
		"ok: approved " + mods[3].Record.Approved.Format("2006-01-02") + ", running",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !mods[0].Invalid || mods[1].State != approval.Changed || mods[2].State != approval.NotApproved || mods[3].State != approval.Approved {
		t.Errorf("states %+v", mods)
	}

	// A changed mod: its review, what changed, every file, its logs.
	ps := ModPages(h.Store, mods[1])
	if want := "Review | changed ch/init.lua | ch/init.lua | ch/mod.toml | Log | Audit log"; titles(ps) != want {
		t.Errorf("pages %q, want %q", titles(ps), want)
	}
	if d := page(ps, "changed ch/init.lua"); d == nil || !d.Diff || d.Old != "local x = 1\n" || d.Text != "local x = 2\n" {
		t.Errorf("diff %+v", d)
	}
	if r := page(ps, "Review"); r == nil || !strings.Contains(r.Text, "CHANGED since you approved it") || !strings.Contains(r.Text, "State: CHANGED") {
		t.Errorf("review %+v", r)
	}
	if l := page(ps, "Log"); l == nil || l.Text != "Nothing recorded for ch\n" {
		t.Errorf("log %+v", l)
	}

	// Nothing from the mod is shown as it would act.
	ps = ModPages(h.Store, mods[2])
	if r := page(ps, "Review"); r == nil || strings.Contains(r.Text, "\u202E") || !strings.Contains(r.Text, "evil") {
		t.Errorf("review %q", r.Text)
	}
	if page(ps, "changed fresh/init.lua") != nil {
		t.Error("a mod never approved has no diff")
	}
	if l := page(ModPages(h.Store, mods[3]), "Log"); l == nil || l.Text != "said \x1b[2J something\n" {
		t.Errorf("log %+v", l) // as it is: the view writes it out
	}
	if ps := ModPages(h.Store, mods[0]); len(ps) != 1 || !strings.Contains(ps[0].Text, "cannot be a mod") {
		t.Errorf("%+v", ps)
	}
}

func TestNoModsFolder(t *testing.T) {
	h := newHome(t)
	if mods, err := Mods(h.Store, nil); err != nil || len(mods) != 0 {
		t.Error(mods, err)
	}
}

func TestSetupsAreFoundFromTheConfigFolder(t *testing.T) {
	h := newHome(t)
	h.write("dots/setup.toml", "covers = ['spot', 'bin']\n")
	h.write("dots/spot/menu.toml", "title = 'Menu'\n")
	h.write("dots/bin/hello", "#!/bin/sh\necho hi\n")
	h.write("other/setup.toml", "covers = ['a']\n")
	h.write("other/a/x.toml", "\n")
	h.write("config/plain.toml", "title = 'mine'\n")
	// One config is a link into a setup; a folder is a link into another.
	os.Symlink(h.Home+"/dots/spot/menu.toml", h.Home+"/config/menu.toml")
	os.Symlink(h.Home+"/other/a", h.Home+"/config/more")
	os.Symlink(h.Home+"/config", h.Home+"/config/loop")

	x, err := h.ReadSetup(h.Home + "/dots")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.ApproveSetup(x); err != nil {
		t.Fatal(err)
	}
	h.write("dots/bin/hello", "#!/bin/sh\necho bye\n")

	setups := Setups(h.Store)
	if len(setups) != 2 {
		t.Fatalf("%d setups: %+v", len(setups), setups)
	}
	dots, other := setups[0], setups[1]
	if dots.Folder != h.Home+"/dots" || dots.State != approval.Changed || dots.Err != nil ||
		strings.Join(dots.Configs, " ") != h.Home+"/config/menu.toml" {
		t.Errorf("dots: %+v", dots)
	}
	if other.Folder != h.Home+"/other" || other.State != approval.NotApproved || other.Err != nil ||
		strings.Join(other.Configs, " ") != h.Home+"/config/more/x.toml" {
		t.Errorf("other: %+v", other)
	}
	if got := SetupName(h.Home, dots); got != "~/dots" {
		t.Error(got)
	}
	if !strings.HasPrefix(SetupSaid(dots), "CHANGED since it was approved on ") || SetupSaid(other) != "not approved" {
		t.Error(SetupSaid(dots), SetupSaid(other))
	}
	// Editing mode is said in its state (#58).
	e, err := h.StartEditing(h.Home+"/dots", time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if got := SetupSaid(Setups(h.Store)[0]); !strings.HasSuffix(got, "; editing until "+e.Until.Format("15:04")+": changed files load") {
		t.Errorf("editing: %q", got)
	}
	h.StopEditing(h.Home + "/dots")
	if got := SetupSaid(Setups(h.Store)[0]); strings.Contains(got, "editing") {
		t.Errorf("stopped: %q", got)
	}

	ps := SetupPages(dots)
	if want := "Review | Commands, and what is not covered | changed bin/hello | bin/hello | setup.toml | spot/menu.toml"; titles(ps) != want {
		t.Errorf("pages %q, want %q", titles(ps), want)
	}
	if d := page(ps, "changed bin/hello"); d == nil || !d.Diff || !strings.Contains(d.Old, "hi") || !strings.Contains(d.Text, "bye") {
		t.Errorf("diff %+v", d)
	}
	if c := page(ps, "Commands, and what is not covered"); c == nil || !strings.Contains(c.Text, "Commands its configs run") {
		t.Errorf("%+v", c)
	}
	if r := page(ps, "Review"); r == nil || !strings.Contains(r.Text, "Covered folders") || !strings.Contains(r.Text, h.Home+"/config/menu.toml") {
		t.Errorf("review %+v", r)
	}
}

func TestASetupThatCannotBeRead(t *testing.T) {
	h := newHome(t)
	h.write("dots/setup.toml", "covers = ['nothere']\n")
	h.write("dots/x.toml", "\n")
	os.MkdirAll(h.Home+"/config", 0o700)
	os.Symlink(h.Home+"/dots/x.toml", h.Home+"/config/x.toml")
	setups := Setups(h.Store)
	if len(setups) != 1 || setups[0].Err == nil || SetupSaid(setups[0]) != "cannot be read" {
		t.Fatalf("%+v", setups)
	}
	if ps := SetupPages(setups[0]); !strings.Contains(ps[0].Text, "not there") {
		t.Errorf("%q", ps[0].Text)
	}
}

// A parser approved with the mod that uses it is approved, in a word too.
func TestAParserApprovedAsPartOfAMod(t *testing.T) {
	h := newHome(t)
	h.write("mods/up/mod.toml", "type='parser'\napi=1\nversion='1'\ndescription='d'\ninput='i'\n[returns]\nx='string?'\n")
	h.write("mods/up/init.lua", "return function() return {} end\n")
	h.write("mods/m/mod.toml", "uses=['up']\n")
	h.write("mods/m/init.lua", "local up = spot.use('up')\n")
	h.approve("m")
	mods, err := Mods(h.Store, nil)
	if err != nil || len(mods) != 2 {
		t.Fatal(mods, err)
	}
	up := mods[1]
	if up.Said != "approved as part of m" || strings.Join(up.PartOf, ",") != "m" {
		t.Errorf("%q %v", up.Said, up.PartOf)
	}
	if short, warn := up.Short(); short != "approved as part of m" || warn {
		t.Errorf("%q %v", short, warn)
	}
	if short, warn := mods[0].Short(); short != "approved" || warn {
		t.Errorf("%q %v", short, warn)
	}
}

func TestShortSaysWhatSaidSays(t *testing.T) {
	for _, c := range []struct {
		m     Mod
		short string
		warn  bool
	}{
		{Mod{Invalid: true}, "cannot be a mod", true},
		{Mod{Err: os.ErrPermission}, "broken", true},
		{Mod{State: approval.Changed}, "CHANGED", true},
		{Mod{State: approval.NotApproved, Said: "not approved: will not run"}, "not approved", true},
		{Mod{State: approval.NotApproved, Said: "approved before 0.11: approve it again, will not run"}, "approved before 0.11", true},
	} {
		if short, warn := c.m.Short(); short != c.short || warn != c.warn {
			t.Errorf("%+v: %q %v", c.m, short, warn)
		}
	}
}

// A log that is a pipe, or a link, is not waited on nor followed.
func TestALogThatIsNoPlainFileIsNotRead(t *testing.T) {
	h := newHome(t)
	h.mod("m", "x")
	os.MkdirAll(h.Dir+"/logs", 0o700)
	os.MkdirAll(h.Dir+"/audit", 0o700)
	if err := syscall.Mkfifo(modd.LogPath(h.Store, "m"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.write("secret", "private\n")
	os.Symlink(h.Home+"/secret", modd.AuditPath(h.Store, "m"))
	mods, _ := Mods(h.Store, nil)
	done := make(chan []Page)
	go func() { done <- ModPages(h.Store, mods[0]) }()
	select {
	case ps := <-done:
		if l := page(ps, "Log"); l == nil || !strings.Contains(l.Text, "not a plain file") {
			t.Errorf("log %+v", l)
		}
		if a := page(ps, "Audit log"); a == nil || strings.Contains(a.Text, "private") || !strings.HasPrefix(a.Text, "Not read") {
			t.Errorf("audit %+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waited on the pipe")
	}
	// Of a long log, the last MB.
	os.Remove(modd.LogPath(h.Store, "m"))
	h.write("state/logs/m.log", strings.Repeat("x", 2<<20)+"END\n")
	l := page(ModPages(h.Store, mods[0]), "Log")
	if !strings.HasPrefix(l.Text, "(only the last MB is shown)\n") || !strings.HasSuffix(l.Text, "END\n") || len(l.Text) > mostRecorded+100 {
		t.Errorf("%d bytes", len(l.Text))
	}
}
