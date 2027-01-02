//go:build gui

package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/scheduler"
)

// jobDialog builds a dialog as the daemon does: its rows read first.
func jobDialog(t *testing.T, toml string, mods config.ModSource) (*dialog, *[]result) {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	path := filepath.Join(t.TempDir(), "d.toml")
	os.WriteFile(path, []byte(toml), 0o600)
	j, err := scheduler.BuildJob(protocol.Request{Op: protocol.OpShow, Config: path, Env: os.Environ(), Dir: t.TempDir()}, mods)
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(j.Cfg, j.Env, j.Dir, nil, mods)
	var ended []result
	d.finish = func(r result) { ended = append(ended, r) }
	t.Cleanup(d.release)
	return d, &ended
}

// A list fed by a command is read again every refresh ms: the selected row
// stays selected wherever it moves, the search stays, and what went is gone.
func TestAListIsReadAgainWhileOpen(t *testing.T) {
	dir := t.TempDir()
	rows := filepath.Join(dir, "rows")
	put(t, rows, "alpha\nbeta\ngamma\n")
	d, ended := jobDialog(t, "[[items]]\ntype='list'\nid='l'\nrefresh=500\nrun='cat "+rows+"'\n[submit]\nstdout='{l}'\n", nil)
	d.onKey(gdk.KEY_Down, 0, nil) // beta
	put(t, rows, "new\nalpha\nbeta\n")
	waitFor(t, "the new rows", func() bool {
		lines, _, _ := listLines(t, d)
		return slices.Equal(lines, []string{"new", "alpha", "beta"})
	})
	if _, sel, _ := listLines(t, d); sel.Selected() != 2 {
		t.Errorf("selected %d, not beta", sel.Selected())
	}
	// The search stays, and filters the rows that come.
	_, _, search := listLines(t, d)
	typeInto(search, "e") // new and beta; typing selects the first
	d.onKey(gdk.KEY_Down, 0, nil)
	put(t, rows, "new\nbeta\ndelta\nomega\n")
	waitFor(t, "the new rows, searched", func() bool {
		lines, _, _ := listLines(t, d)
		return slices.Equal(lines, []string{"new", "beta", "delta", "omega"}) && search.Text() == "e"
	})
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "beta\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
}

// Without refresh, F5 reads the rows again. A reading that fails is said and
// the rows stay; the next one that works takes the words away.
func TestF5ReadsAListAgain(t *testing.T) {
	dir := t.TempDir()
	rows := filepath.Join(dir, "rows")
	put(t, rows, "alpha\nbeta\n")
	d, _ := jobDialog(t, "[[items]]\ntype='list'\nid='l'\nrun='cat "+rows+" || { echo gone-away >&2; exit 1; }'\n", nil)
	put(t, rows, "alpha\nbeta\ngamma\n")
	settleLoop()
	if lines, _, _ := listLines(t, d); len(lines) != 2 {
		t.Fatalf("read again without being asked: %v", lines)
	}
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "gamma", func() bool { lines, _, _ := listLines(t, d); return len(lines) == 3 })
	os.Remove(rows)
	d.onKey(gdk.KEY_r, gdk.ControlMask, nil)
	waitFor(t, "why", func() bool { return strings.Contains(errorShown(d), "gone-away") })
	if lines, _, _ := listLines(t, d); len(lines) != 3 {
		t.Errorf("the rows went with the failure: %v", lines)
	}
	put(t, rows, "alpha\n")
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "the rows and no words", func() bool {
		lines, _, _ := listLines(t, d)
		return len(lines) == 1 && errorShown(d) == ""
	})
}

// Ticks stay on rows that stay, by name, though their detail changes; a row
// that went is not ticked any more.
func TestTicksOfAListReadAgain(t *testing.T) {
	dir := t.TempDir()
	rows := filepath.Join(dir, "rows")
	put(t, rows, "alpha\t1\nbeta\t2\ngamma\t3\n")
	d, ended := jobDialog(t, "[[items]]\ntype='list'\nid='l'\ncheck=true\ndetails=true\nrun='cat "+rows+"'\n[submit]\nstdout='{l}'\n", nil)
	m := &openMenu{t: t, d: d}
	d.onKey(gdk.KEY_Tab, 0, nil) // alpha
	d.onKey(gdk.KEY_Tab, 0, nil) // beta
	if summary(m) != "2 ticked: alpha, beta" {
		t.Fatalf("%q", summary(m))
	}
	put(t, rows, "alpha\t9\ngamma\t3\n")
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "beta gone", func() bool { return summary(m) == "1 ticked: alpha" })
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "alpha\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
}

// watchMods tells of a value as it changes, as the daemon does.
type watchMods struct {
	fakeMods
	updates chan config.ModUpdate
	stopped chan struct{}
}

func (w *watchMods) Watch(full string) (<-chan config.ModUpdate, func(), error) {
	return w.updates, func() { close(w.stopped) }, nil
}

// A list of a mod's value follows it: new rows come as the mod gives them,
// the selected row (by key) stays, and closing ends the watch.
func TestAListFollowsItsMod(t *testing.T) {
	rows := func(r ...string) json.RawMessage {
		var out []map[string]any
		for _, s := range r {
			label, key, _ := strings.Cut(s, "=")
			out = append(out, map[string]any{"label": label, "key": key})
		}
		b, _ := json.Marshal(out)
		return b
	}
	m := &watchMods{updates: make(chan config.ModUpdate, 1), stopped: make(chan struct{})}
	m.values = map[string]string{"net.wifi": string(rows("home=h", "work=w"))}
	d, ended := jobDialog(t, "[[items]]\ntype='list'\nid='l'\nfrom='net.wifi'\n[submit]\nstdout='{l}'\n", m)
	d.onKey(gdk.KEY_Down, 0, nil) // work
	m.updates <- config.ModUpdate{Result: rows("cafe=c", "home=h", "work (5G)=w")}
	waitFor(t, "the new rows", func() bool {
		lines, _, _ := listLines(t, d)
		return slices.Equal(lines, []string{"cafe", "home", "work (5G)"})
	})
	if _, sel, _ := listLines(t, d); sel.Selected() != 2 {
		t.Errorf("selected %d, not work", sel.Selected())
	}
	// An error is said, and the rows stay.
	m.updates <- config.ModUpdate{Err: "wifi is off"}
	waitFor(t, "why", func() bool { return strings.Contains(errorShown(d), "wifi is off") })
	if lines, _, _ := listLines(t, d); len(lines) != 3 {
		t.Errorf("%v", lines)
	}
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "w\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
	d.release()
	select {
	case <-m.stopped:
	case <-time.After(2 * time.Second):
		t.Error("the watch did not end with the dialog")
	}
}

// A menu page with refresh is fetched again while shown: the selected row
// stays by its key wherever it moves; a page without refresh is not.
func TestMenuPageRefresh(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	put(t, rows, "a\nb\nc\n")
	m := openFed(t, "[page.main]\nrun='cat "+rows+"'\nrefresh=500\nthen='still'\n[page.still]\nrun='cat "+rows+"'\nexec='true'\n", nil, "")
	m.waitRows("a | b | c")
	m.press(gdk.KEY_Down, gdk.KEY_Down) // c
	put(t, rows, "new\na\nb\nc\n")
	m.waitRows("new | a | b | c")
	if _, _, sel := m.state(); sel != 3 {
		t.Errorf("selected %d, not c", sel)
	}
	m.press(gdk.KEY_Return) // the page without refresh
	m.waitRows("new | a | b | c")
	put(t, rows, "x\n")
	settle(1200 * time.Millisecond)
	if _, got, _ := m.state(); strings.Join(got, " | ") != "new | a | b | c" {
		t.Errorf("a page without refresh was fetched again: %v", got)
	}
}

// Switch rows of a command whose positions state says keep them when the rows
// are read again, whatever ends first.
func TestSwitchRowsReadAgainKeepTheirState(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	put(t, rows, "ssh\tsshd\ncups\tcups\n")
	d, _ := jobDialog(t, "[[items]]\ntype='list'\nid='l'\nswitches=true\nrun='sleep 0.2; cat "+rows+"'\nstate='printf \"sshd\\ton\\ncups\\toff\\n\"'\n", nil)
	realize(t, d)
	on := func() int { return len(allByClass(d.root, "spot-on")) }
	waitFor(t, "ssh on", func() bool { return on() == 1 })
	put(t, rows, "ssh\tsshd\ncups\tcups\nnfs\tnfs\n")
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "nfs", func() bool { lines, _, _ := listLines(t, d); return len(lines) == 3 })
	settleLoop()
	if on() != 1 {
		t.Errorf("%d rows on after reading again", on())
	}
}

// In a collapsible list the selected row stays in its own group.
func TestCollapsibleReadAgainKeepsTheGroup(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	put(t, rows, "eth0\tup\nwlan0\tup\n")
	d, _ := jobDialog(t, "[[items]]\ntype='collapsible'\ngrouped=true\nopen=true\nitems=['l']\n[[items]]\ntype='list'\nid='l'\nrun='cat "+rows+"'\n[submit]\nstdout='{l}'\n", nil)
	lines, sel, _ := listLines(t, d)
	if len(lines) != 4 || strings.TrimSpace(lines[3]) != "up" {
		t.Fatalf("%q", lines)
	}
	sel.SetSelected(3) // wlan0's up
	put(t, rows, "eth0\tup\neth0\tdown\nwlan0\tup\n")
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "down", func() bool { l, _, _ := listLines(t, d); return len(l) == 5 })
	lines, sel, _ = listLines(t, d)
	if want := len(lines) - 1; int(sel.Selected()) != want {
		t.Errorf("selected %d of %q, not wlan0's up", sel.Selected(), lines)
	}
}

// What could not be had when the dialog opened goes when a reading works.
func TestAnOpeningFailureGoes(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	d, _ := jobDialog(t, "[[items]]\ntype='list'\nid='l'\nrun='cat "+rows+" || { echo not-yet >&2; exit 1; }'\n", nil)
	realize(t, d)
	waitFor(t, "why", func() bool { return strings.Contains(errorShown(d), "not-yet") })
	put(t, rows, "alpha\n")
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "rows and no words", func() bool { l, _, _ := listLines(t, d); return len(l) == 1 && errorShown(d) == "" })
}

// A menu page being fetched again keeps its rows to search, and a ticked row
// that went is no longer ticked.
func TestMenuFetchedAgainCanBeSearched(t *testing.T) {
	rows := filepath.Join(t.TempDir(), "rows")
	put(t, rows, "a\nb\nc\n")
	m := openFed(t, "[page.main]\nrun='sleep \"$(cat "+rows+".wait 2>/dev/null || echo 0)\"; cat "+rows+"'\ncheck=true\nexec='true'\n", nil, "")
	m.waitRows("a | b | c")
	m.press(gdk.KEY_Down, gdk.KEY_Tab) // b ticked
	if m.ticked() == "" || m.ticked() == "(hidden)" {
		t.Fatalf("not ticked: %q", m.ticked())
	}
	put(t, rows+".wait", "1")
	put(t, rows, "a\nc\n")
	m.press(gdk.KEY_F5)
	m.search("c")
	if _, got, _ := m.state(); strings.Join(got, " | ") != "c" {
		t.Errorf("while fetched again: %v", got)
	}
	m.search("")
	m.waitRows("a | c")
	if got := m.ticked(); strings.Contains(got, "b") {
		t.Errorf("b went but is ticked: %q", got)
	}
}
