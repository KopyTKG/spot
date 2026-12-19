//go:build gui

package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/protocol"
)

// A menu three pages deep, two of whose pages hold a "Kitty".
const treeMenu = `
title = "Menu"
[[page.main.entry]]
label = "  Install"
page = "install"
[[page.main.entry]]
label = "  Remove"
page = "remove"
[[page.main.entry]]
label = "Kit list"
exec = "printf here > OUT"
[page.install]
title = "Install"
[[page.install.entry]]
label = "Other"
exec = "true"
[[page.install.entry]]
label = "  Terminal"
page = "install-term"
[page.install-term]
title = "Terminal"
[[page.install-term.entry]]
label = "Kitty"
exec = "printf install > OUT"
[page.remove]
title = "Remove"
[[page.remove.entry]]
label = "Kitty"
exec = "printf remove > OUT"
[[page.remove.entry]]
label = "Home"
page = "main"
`

type openMenu struct {
	t     *testing.T
	d     *dialog
	ended []result
	out   string
}

func newOpenMenu(t *testing.T, toml, page string, back *config.BackSpec) *openMenu {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	m := &openMenu{t: t, out: filepath.Join(t.TempDir(), "ran")}
	cfg, err := config.ParseConfig([]byte(strings.ReplaceAll(toml, "OUT", m.out)), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	m.d = newMenu(cfg, "/tmp/menu.toml", page, os.Environ(), t.TempDir(), back, nil)
	m.d.finish = func(r result) { m.ended = append(m.ended, r) }
	return m
}

func (m *openMenu) press(keys ...uint) {
	for _, k := range keys {
		m.d.onKey(k, 0, nil)
	}
}

// find walks the widgets of the menu.
func find[T gtk.Widgetter](w gtk.Widgetter, out *[]T) {
	if x, ok := w.(T); ok {
		*out = append(*out, x)
	}
	for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
		find(c, out)
	}
}

func (m *openMenu) state() (title string, rows []string, selected int) {
	var views []*gtk.ListView
	find[*gtk.ListView](m.d.root, &views)
	sel := views[0].Model().Cast().(*gtk.SingleSelection)
	for i := uint(0); i < sel.NItems(); i++ {
		rows = append(rows, config.WithoutIcon(sel.Item(i).Cast().(*gtk.StringObject).String()))
	}
	var labels []*gtk.Label
	find[*gtk.Label](m.d.root, &labels)
	for _, l := range labels {
		if l.HasCSSClass("spot-title") && l.Visible() {
			title = l.Text()
		}
	}
	var headers []*gtk.CenterBox
	find[*gtk.CenterBox](m.d.root, &headers)
	if headers[0].Visible() {
		title = "‹ " + headers[0].CenterWidget().(*gtk.Label).Text()
	}
	return title, rows, int(sel.Selected())
}

func (m *openMenu) is(what, title, rows string, selected int) {
	m.t.Helper()
	gotTitle, gotRows, gotSel := m.state()
	if gotTitle != title || strings.Join(gotRows, " | ") != rows || gotSel != selected {
		m.t.Errorf("%s: %q [%s] row %d, want %q [%s] row %d", what, gotTitle, strings.Join(gotRows, " | "), gotSel, title, rows, selected)
	}
}

func (m *openMenu) search(text string) {
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &s)
	s[0].SetText(text) // the menu catches up when Enter is pressed, or after GTK's delay
	ctx := glib.MainContextDefault()
	for end := time.Now().Add(400 * time.Millisecond); time.Now().Before(end); {
		ctx.Iteration(false)
		time.Sleep(5 * time.Millisecond)
	}
}

func (m *openMenu) ran(want string) {
	m.t.Helper()
	for range 200 {
		if b, _ := os.ReadFile(m.out); string(b) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b, _ := os.ReadFile(m.out)
	m.t.Errorf("ran %q, want %q", b, want)
}

const top = "Install | Remove | Kit list"

func TestMenuPagesAndBack(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "", nil)
	m.is("start", "Menu", top, 0)
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.is("into Remove", "‹ Remove", "Kitty | Home", 0)
	m.press(gdk.KEY_BackSpace)
	m.is("Back lands on what was entered", "Menu", top, 1)
	m.press(gdk.KEY_BackSpace)
	m.is("nothing above the first page", "Menu", top, 1)
	m.press(gdk.KEY_Up, gdk.KEY_Return, gdk.KEY_Down, gdk.KEY_Return)
	m.is("two down", "‹ Terminal", "Kitty", 0)
	m.d.onKey(gdk.KEY_Left, gdk.AltMask, nil)
	m.is("one up", "‹ Install", "Other | Terminal", 1)
	m.press(gdk.KEY_Escape)
	if len(m.ended) != 1 || m.ended[0].submitted || m.ended[0].code != 0 {
		t.Errorf("Esc: %+v", m.ended)
	}
}

func TestMenuSearchGoesDeeper(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "", nil)
	m.search("kit")
	m.is("here first, then deeper with the way", "Menu", "Kit list | Remove › Kitty | Install › Terminal › Kitty", 0)
	m.search("inst kit")
	m.is("the way is searched too", "Menu", "Install › Terminal › Kitty", 0)
	m.search("zzzz")
	m.is("nothing", "Menu", "", int(gtk.InvalidListPosition))
	m.press(gdk.KEY_Return)
	if len(m.ended) != 0 {
		t.Errorf("Enter on nothing: %+v", m.ended)
	}
	m.search("inst kit")
	m.press(gdk.KEY_Return)
	if len(m.ended) != 1 || !m.ended[0].submitted || m.ended[0].then != thenNothing {
		t.Errorf("%+v", m.ended)
	}
	m.ran("install")
}

func TestMenuSearchedPageKeepsTheWayBack(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "", nil)
	m.search("terminal")
	m.is("a page deeper down", "Menu", "Install › Terminal | Install › Terminal › Kitty", 0)
	m.press(gdk.KEY_Return)
	m.is("there", "‹ Terminal", "Kitty", 0)
	m.press(gdk.KEY_BackSpace)
	m.is("Back goes up the real way", "‹ Install", "Other | Terminal", 1)
	m.press(gdk.KEY_BackSpace)
	m.is("and up again", "Menu", top, 0)
}

// Pages that lead back to one another: searching ends, and shows no page above.
func TestMenuSearchWithCircles(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "", nil)
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.search("kit")
	m.is("only what is below", "‹ Remove", "Kitty", 0)
}

// Enter right after typing takes what is typed, not what was on screen.
func TestMenuEnterBeforeTheSearchCatchesUp(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "", nil)
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &s)
	s[0].SetText("kit list")
	m.press(gdk.KEY_Return)
	m.ran("here")
}

func TestMenuOpenedOnAPage(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "install-term", nil)
	m.is("there", "‹ Terminal", "Kitty", 0)
	m.press(gdk.KEY_BackSpace)
	m.is("up", "‹ Install", "Other | Terminal", 1)
	m.press(gdk.KEY_BackSpace)
	m.is("top", "Menu", top, 0)
}

func TestMenuBackBeyondTheMenu(t *testing.T) {
	out := filepath.Join(t.TempDir(), "back")
	m := newOpenMenu(t, treeMenu, "", &config.BackSpec{Label: "‹ Power", Cmd: "printf %s \"x$SPOT_BACK\" > " + out})
	m.is("the first page offers it", "‹ Menu", top, 0)
	m.press(gdk.KEY_BackSpace)
	if len(m.ended) != 1 || m.ended[0].code != protocol.ExitBack {
		t.Fatalf("%+v", m.ended)
	}
	m.out = out
	m.ran("x")
}

func TestMenuCommands(t *testing.T) {
	out := t.TempDir() + "/o"
	env := []string{"PATH=/usr/bin", "SPOT_BACK=somebody else's"}
	cfg := &config.Config{Menu: &config.MenuConfig{Terminal: "env WRAPPED=1"}}
	row := func(e config.Entry) menuRow { return menuRow{entry: e, page: "p's"} }

	cmd, got := menuCommand(cfg, "/c/menu.toml", row(config.Entry{Exec: "x y"}), env, nil)
	if cmd != "x y" || strings.Join(got, " ") != "PATH=/usr/bin" {
		t.Errorf("exec: %q %q", cmd, got)
	}
	_, got = menuCommand(cfg, "/c d/it's.toml", row(config.Entry{Exec: "x", Back: true}), env, nil)
	// The Back command, run as a shell would, gets its words unharmed.
	back := strings.TrimPrefix(got[len(got)-1], "SPOT_BACK=")
	words, _, _, _, _ := runCommand(context.Background(), nil, `set -- `+back+`; shift; printf '[%s]' "$@"`, env, "/")
	if words != "[--page][p's][/c d/it's.toml]" {
		t.Errorf("back: %q from %q", words, back)
	}
	for _, text := range []string{"it's $HOME; `id` && echo \"q\"", "-x\nsecond line"} {
		cmd, _ = menuCommand(cfg, "/c", row(config.Entry{Terminal: "printf %s " + shellQuote(text) + " > " + out}), env, nil)
		if _, se, status, _, _ := runCommand(context.Background(), nil, cmd, env, "/"); status != 0 {
			t.Fatalf("terminal: %s", se)
		}
		if b, _ := os.ReadFile(out); string(b) != text {
			t.Errorf("terminal: %q", b)
		}
	}
	cmd, _ = menuCommand(cfg, "/c", row(config.Entry{Open: "https://x/?a=1&b='; id"}), env, nil)
	if words, _, _, _, _ := runCommand(context.Background(), nil, strings.Replace(cmd, "xdg-open", "printf '[%s]'", 1), env, "/"); words != "[https://x/?a=1&b='; id]" {
		t.Errorf("open: %q from %q", words, cmd)
	}
	if !strings.HasPrefix(cmd, "xdg-open ") {
		t.Errorf("open runs %q", cmd)
	}
}

const gridMenu = `
[menu]
columns = 4
[[page.main.entry]]
label = "\uf019  One"
page = "list"
[[page.main.entry]]
label = "Two"
exec = "printf two > OUT"
[[page.main.entry]]
label = "Three"
exec = "true"
[[page.main.entry]]
label = "Four"
exec = "true"
[[page.main.entry]]
label = "Five"
exec = "true"
[[page.main.entry]]
label = "Six"
exec = "printf six > OUT"
[page.list]
columns = 1
[[page.list.entry]]
label = "In a list"
exec = "true"
`

func (m *openMenu) grid() (labels []string, cursor int) {
	var kids []*gtk.FlowBoxChild
	find[*gtk.FlowBoxChild](m.d.root, &kids)
	cursor = -1
	for i, k := range kids {
		var ls []*gtk.Label
		find[*gtk.Label](k, &ls)
		labels = append(labels, ls[len(ls)-1].Text())
		if k.HasCSSClass("spot-cursor") {
			cursor = i
		}
	}
	return labels, cursor
}

func TestMenuAsAGrid(t *testing.T) {
	m := newOpenMenu(t, gridMenu, "", nil)
	at := func(what string, want int) {
		t.Helper()
		if _, c := m.grid(); c != want {
			t.Errorf("%s: cursor on %d, want %d", what, c, want)
		}
	}
	if l, _ := m.grid(); strings.Join(l, ",") != "One,Two,Three,Four,Five,Six" {
		t.Fatal(l)
	}
	at("start", 0)
	m.press(gdk.KEY_Right, gdk.KEY_Right)
	at("right", 2)
	m.press(gdk.KEY_Down)
	at("down into the short row", 5)
	m.press(gdk.KEY_Up, gdk.KEY_Up)
	at("up", 1)
	m.press(gdk.KEY_Down, gdk.KEY_Left, gdk.KEY_Left, gdk.KEY_Left, gdk.KEY_Left, gdk.KEY_Left, gdk.KEY_Left)
	at("stops at the first", 0)
	// A page that asks for a list gets one, and Back returns to the tile.
	m.press(gdk.KEY_Return)
	if l, _ := m.grid(); len(l) != 0 {
		t.Error("tiles on a list page", l)
	}
	m.is("the list page", "‹ list", "In a list", 0)
	m.press(gdk.KEY_BackSpace)
	at("back", 0)
	// Typing turns it into the list; Left and Right are then the search's.
	m.search("six")
	if l, _ := m.grid(); len(l) != 0 {
		t.Error("tiles while searching", l)
	}
	if m.d.onKey(gdk.KEY_Left, 0, nil) {
		t.Error("Left was taken from the search")
	}
	m.press(gdk.KEY_Return)
	m.ran("six")
}

func TestMenuGridRuns(t *testing.T) {
	m := newOpenMenu(t, gridMenu, "", nil)
	m.press(gdk.KEY_Right, gdk.KEY_Return)
	m.ran("two")
}

// search = false: no box while nothing is typed; typing brings it with what
// was typed and searches as ever; empty again, it goes. Shortcuts and a
// space start nothing, and Backspace on no search still goes back.
func TestMenuWithoutASearchBox(t *testing.T) {
	m := newOpenMenu(t, treeMenu+"\n[menu]\nsearch = false\n", "", nil)
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &s)
	box := s[0]
	if box.Visible() {
		t.Fatal("the box is shown")
	}
	m.d.onKey(gdk.KEY_k, gdk.ControlMask, nil)
	m.press(gdk.KEY_space)
	if box.Visible() || box.Text() != "" {
		t.Fatalf("a shortcut or a space started a search: %q", box.Text())
	}
	m.press(gdk.KEY_k)
	if !box.Visible() || box.Text() != "k" {
		t.Fatalf("typing: shown %v, %q", box.Visible(), box.Text())
	}
	m.search("kit")
	m.is("it searches", "Menu", "Kit list | Remove › Kitty | Install › Terminal › Kitty", 0)
	m.search("")
	if box.Visible() {
		t.Error("empty, the box stays")
	}
	m.is("all again", "Menu", "Install | Remove | Kit list", 0)
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.is("a page", "‹ Remove", "Kitty | Home", 0)
	m.press(gdk.KEY_BackSpace)
	m.is("Backspace goes back", "Menu", "Install | Remove | Kit list", 1)
}

// Without [menu] search, the box is there as ever.
func TestMenuSearchBoxByDefault(t *testing.T) {
	m := newOpenMenu(t, treeMenu, "", nil)
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &s)
	if !s[0].Visible() {
		t.Error("the box is hidden")
	}
}

// Which keys start a search with the box hidden.
func TestMenuKeysThatStartASearch(t *testing.T) {
	for _, c := range []struct {
		name      string
		key       uint
		state     gdk.ModifierType
		ok, paste bool
	}{
		{"a letter", gdk.KEY_k, 0, true, false},
		{"Shift: a capital", gdk.KEY_K, gdk.ShiftMask, true, false},
		{"a dead key (Czech ó, ť)", gdk.KEY_dead_acute, 0, true, false},
		{"a dead caron", gdk.KEY_dead_caron, 0, true, false},
		{"compose", gdk.KEY_Multi_key, 0, true, false},
		{"Ctrl+V", gdk.KEY_v, gdk.ControlMask, true, true},
		{"Shift+Insert", gdk.KEY_Insert, gdk.ShiftMask, true, true},
		{"Ctrl+K", gdk.KEY_k, gdk.ControlMask, false, false},
		{"Meta+k", gdk.KEY_k, gdk.MetaMask, false, false},
		{"Hyper+k", gdk.KEY_k, gdk.HyperMask, false, false},
		{"Space", gdk.KEY_space, 0, false, false},
		{"Tab", gdk.KEY_Tab, 0, false, false},
		{"Left", gdk.KEY_Left, 0, false, false},
		{"Home", gdk.KEY_Home, 0, false, false},
		{"Delete", gdk.KEY_Delete, 0, false, false},
		{"Shift alone", gdk.KEY_Shift_L, 0, false, false},
		{"F2", gdk.KEY_F2, 0, false, false},
	} {
		if ok, paste := mayType(c.key, c.state); ok != c.ok || paste != c.paste {
			t.Errorf("%s: %v %v", c.name, ok, paste)
		}
	}
}

// In a window the key itself goes to the box's text (forward): what the
// text takes keeps the box, what it refuses hides it again; a Shift'd
// letter without a key press to forward is its capital.
func TestMenuHiddenSearchForwardsTheKey(t *testing.T) {
	m := newOpenMenu(t, treeMenu+"\n[menu]\nsearch = false\n", "", nil)
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &s)
	box := s[0]
	var got gtk.Widgetter
	m.d.forward = func(w gtk.Widgetter) bool { got = w; return false } // a key the text does not take
	m.press(gdk.KEY_dead_acute)
	if _, ok := got.(*gtk.Text); !ok || box.Visible() {
		t.Fatalf("forwarded to %T; shown %v", got, box.Visible())
	}
	m.d.forward = func(w gtk.Widgetter) bool { return true } // a dead key waiting for its letter
	m.press(gdk.KEY_dead_acute)
	if !box.Visible() || box.Text() != "" {
		t.Errorf("a dead key taken: shown %v, %q", box.Visible(), box.Text())
	}
	m.search("x")
	m.search("")                                             // empty again: hidden
	m.d.forward = func(w gtk.Widgetter) bool { return true } // a paste with nothing to paste
	m.d.onKey(gdk.KEY_v, gdk.ControlMask, nil)
	if box.Visible() {
		t.Error("an empty paste left the box")
	}
	m.search("kit") // the paste comes late
	if !box.Visible() {
		t.Error("text came, the box did not")
	}
	m.search("")
	m.d.forward = nil
	m.d.onKey(gdk.KEY_K, gdk.ShiftMask, nil)
	if box.Text() != "K" {
		t.Errorf("Shift+k: %q", box.Text())
	}
}
