//go:build gui

package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

const partsMenu = `
[[page.main.entry]]
heading = "Switches"
[[page.main.entry]]
label = "Night light"
state = "cat DIR/night"
on_change = "printf %s {value} > DIR/night"
[[page.main.entry]]
label = "Broken"
state = "exit 3"
on_change = "touch DIR/broken-changed"
[[page.main.entry]]
label = "Refuses"
state = "echo off"
on_change = "echo no way >&2; exit 1"
look = "checkbox"
[[page.main.entry]]
heading = "Session"
[[page.main.entry]]
label = "Remove"
keywords = "uninstall delete"
exec = "printf removed > DIR/ran"
[[page.main.entry]]
label = "Reboot"
exec = "printf rebooted > DIR/ran"
confirm = "Reboot now?"
`

func parts(t *testing.T) (*openMenu, string) {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(dir+"/night", []byte("false"), 0o600)
	m := newOpenMenu(t, strings.ReplaceAll(partsMenu, "DIR", dir), "", nil)
	onScreen(t, m.d)
	return m, dir
}

func (m *openMenu) selectedRow() string {
	_, rows, sel := m.state()
	if sel < 0 || sel >= len(rows) {
		return "-"
	}
	return rows[sel]
}

// switches is what the rows' switches show, by the classes of their rows.
func (m *openMenu) marked(class string) int {
	var boxes []*gtk.Box
	find[*gtk.Box](m.d.root, &boxes)
	n := 0
	for _, b := range boxes {
		if b.HasCSSClass("spot-menu-row") && b.HasCSSClass(class) && b.Mapped() {
			n++
		}
	}
	return n
}

func TestMenuHeadingsAndSearchWords(t *testing.T) {
	m, dir := parts(t)
	// The heading is not where one starts, and the arrows pass it by.
	if got := m.selectedRow(); got != "Night light" {
		t.Fatalf("starts on %q", got)
	}
	m.press(gdk.KEY_Up)
	if got := m.selectedRow(); got != "Night light" {
		t.Errorf("up from the first: %q", got)
	}
	m.press(gdk.KEY_Down, gdk.KEY_Down, gdk.KEY_Down)
	if got := m.selectedRow(); got != "Remove" {
		t.Errorf("past the heading: %q", got)
	}
	m.press(gdk.KEY_Up)
	if got := m.selectedRow(); got != "Refuses" {
		t.Errorf("back past it: %q", got)
	}
	// A heading shows only above something that matches; hidden words count.
	m.search("uninst")
	_, rows, _ := m.state()
	if strings.Join(rows, ",") != "Session,Remove" || m.selectedRow() != "Remove" {
		t.Errorf("%q, on %q", rows, m.selectedRow())
	}
	m.search("re")
	_, rows, _ = m.state()
	if rows[0] != "Switches" || m.selectedRow() == "Switches" || m.selectedRow() == "Session" {
		t.Errorf("%q, on %q", rows, m.selectedRow())
	}
	m.search("zzzz")
	if _, rows, _ = m.state(); len(rows) != 0 {
		t.Errorf("%q", rows)
	}
	m.press(gdk.KEY_Down, gdk.KEY_Up, gdk.KEY_Return)
	m.search("delete")
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return logged(dir+"/ran") == "removed" }) {
		t.Errorf("%q", logged(dir+"/ran"))
	}
}

func TestMenuSwitches(t *testing.T) {
	m, dir := parts(t)
	if !pump(func() bool { return m.marked("spot-unknown") == 1 && m.problem() != "" }) {
		t.Fatal("the one that cannot be read:", m.marked("spot-unknown"), m.problem())
	}
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return logged(dir+"/night") == "true" && m.marked("spot-on") == 1 }) {
		t.Fatal("not flipped:", logged(dir+"/night"), m.marked("spot-on"))
	}
	if len(m.ended) != 0 || m.selectedRow() != "Night light" {
		t.Fatal("the menu moved or closed:", m.ended, m.selectedRow())
	}
	// An unknown switch is not changed on a guess.
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	settle(400 * time.Millisecond)
	if _, err := os.Stat(dir + "/broken-changed"); err == nil {
		t.Error("an unknown switch was changed")
	}
	// A change that fails is not shown as done.
	m.press(gdk.KEY_Down)
	settle(300 * time.Millisecond)
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return strings.Contains(m.problem(), "no way") }) {
		t.Fatal(m.problem())
	}
	settle(400 * time.Millisecond)
	if m.marked("spot-on") != 1 {
		t.Error("a failed change shows as on", m.marked("spot-on"))
	}
	// A change made elsewhere is read again after a flip, found by a search too.
	m.search("night")
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return logged(dir+"/night") == "false" }) || len(m.ended) != 0 {
		t.Error("from a search:", logged(dir+"/night"), m.ended)
	}
}

func TestMenuConfirm(t *testing.T) {
	m, dir := parts(t)
	m.search("reboot")
	m.press(gdk.KEY_Return)
	if !menuOpen(m.d) || len(m.ended) != 0 {
		t.Fatal("not asked")
	}
	// Enter twice does nothing: Cancel is chosen to begin with.
	m.press(gdk.KEY_Return)
	if menuOpen(m.d) || len(m.ended) != 0 || logged(dir+"/ran") != "" {
		t.Fatal("went ahead", m.ended)
	}
	m.press(gdk.KEY_Return, gdk.KEY_Escape)
	if menuOpen(m.d) || len(m.ended) != 0 {
		t.Fatal("Esc")
	}
	m.press(gdk.KEY_Return, gdk.KEY_Down, gdk.KEY_Return)
	if !pump(func() bool { return logged(dir+"/ran") == "rebooted" }) || len(m.ended) != 1 {
		t.Error("yes did nothing", m.ended)
	}
}

// A mod's page gives headings and switch rows, never a command.
func TestMenuModSwitches(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte("[page.main]\nfrom='m.rows'\ncall='m.set'\n"), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	mods := &menuMods{values: map[string]string{"m.rows": `[{"label":"Outlets","heading":true,"state":true},{"label":"Lamp","key":"lamp","state":false},{"label":"Fan","key":"-f","state":true}]`}}
	d := newMenu(cfg, "/tmp/menu.toml", "", os.Environ(), t.TempDir(), nil, mods)
	m := &openMenu{t: t, d: d}
	d.finish = func(r result) { m.ended = append(m.ended, r) }
	onScreen(t, d)
	if !pump(func() bool { return m.selectedRow() == "Lamp" }) {
		t.Fatal(m.selectedRow())
	}
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return strings.Count(mods.log(), "get m.rows") == 2 }) {
		t.Fatal("not asked again:", mods.log())
	}
	if !strings.Contains(mods.log(), "m.set(lamp,true)") || len(m.ended) != 0 {
		t.Error(mods.log(), m.ended)
	}
	settle(200 * time.Millisecond)
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	settle(300 * time.Millisecond)
	if strings.Contains(mods.log(), "-f") || m.problem() == "" {
		t.Error("a leading dash:", mods.log(), m.problem())
	}
}

func TestMenuPartsConfig(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }
	for entry, want := range map[string]string{
		"heading='a'\nexec='x'":                            "no other keys",
		"heading='a'\nlabel='b'":                           "no other keys",
		"label='a'\nstate='x'":                             "both state and on_change",
		"label='a'\non_change='x'":                         "both state and on_change",
		"label='a'\nexec='x'\nstate='y'\non_change='z'":    "exactly one",
		"label='a'\nexec='x'\nlook='button'":               "go with a switch",
		"label='a'\nstate='x'\non_change='y'\nlook='knob'": "unknown",
		"label='a'\npage='main'\nconfirm='sure?'":          "confirm goes",
	} {
		_, err := config.ParseConfig([]byte("[[page.main.entry]]\n"+entry+"\n"), noEnv)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", entry, err, want)
		}
	}
	if _, err := config.ParseConfig([]byte("[page.main]\ncolumns=2\n[[page.main.entry]]\nheading='a'\n"), noEnv); err == nil {
		t.Error("a heading in a grid")
	}
}
