//go:build gui

package ui

import (
	"os"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// openFed opens a menu with mods, OUT in the config being a file of the test.
func openFed(t *testing.T, toml string, mods *menuMods, page string) *openMenu {
	t.Helper()
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	m := &openMenu{t: t, out: t.TempDir() + "/ran"}
	cfg, err := config.ParseConfig([]byte(strings.ReplaceAll(toml, "OUT", m.out)), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	var src config.ModSource
	if mods != nil {
		src = mods
	}
	env := append(os.Environ(), "SPOT_PICKED=inherited", "SPOT_VALUES=inherited", "SPOT_QUERY=inherited")
	m.d = newMenu(cfg, "/tmp/menu.toml", page, env, t.TempDir(), nil, src)
	m.d.finish = func(r result) { m.ended = append(m.ended, r) }
	return m
}

// ticked is what the line under the list says.
func (m *openMenu) ticked() string {
	var labels []*gtk.Label
	find[*gtk.Label](m.d.root, &labels)
	for _, l := range labels {
		if l.HasCSSClass("spot-checked") {
			if !l.Visible() {
				return "(hidden)"
			}
			return l.Text()
		}
	}
	return "(none)"
}

const pickMenu = `
[page.main]
run  = "printf '%s\\t%s\\n' node node evil '$(touch OUT.evil)'"
then = "versions"
[page.versions]
run  = 'printf "%s-1\n%s-2\n" "$SPOT_PICKED" "$SPOT_PICKED"'
exec = 'printf "%s@%s|%s" "$SPOT_PICKED" "$SPOT_VALUE" "$SPOT_PICKED_LABEL" > OUT'
`

// A page reached by a pick has its rows for that pick, fetched again for
// another, and the pick is in its command's environment, never in a command.
func TestMenuPageOfThePickBefore(t *testing.T) {
	m := openFed(t, pickMenu, nil, "")
	m.waitRows("node | evil")
	m.press(gdk.KEY_Return)
	m.waitRows("node-1 | node-2")
	m.press(gdk.KEY_BackSpace)
	m.waitRows("node | evil")
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	evil := "$(touch " + m.out + ".evil)"
	m.waitRows(evil + "-1 | " + evil + "-2")
	m.press(gdk.KEY_BackSpace, gdk.KEY_Up, gdk.KEY_Return)
	m.waitRows("node-1 | node-2") // kept from the first time
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.ran("node@node-2|node")
	if _, err := os.Stat(m.out + ".evil"); err == nil {
		t.Error("a pick ran something")
	}
}

// ask: a mod's request gives the rows, asked with the pick.
func TestMenuRowsAskedOfAMod(t *testing.T) {
	mods := &menuMods{values: map[string]string{"m.tools": `["node","go"]`},
		answer: func(full string, args []string) string {
			return `[{"label":"` + args[0] + ` 1","key":"` + args[0] + `@1"}]`
		}}
	m := openFed(t, `
[page.main]
from = "m.tools"
then = "v"
[page.v]
ask  = "m.versions"
call = "m.use"
`, mods, "")
	m.waitRows("node | go")
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.waitRows("go 1")
	m.press(gdk.KEY_Return)
	if !pump(func() bool { return len(m.ended) == 1 }) || !strings.Contains(mods.log(), "ask m.versions(go) m.use(go@1)") {
		t.Errorf("%v %s", m.ended, mods.log())
	}
}

const checkMenu = `
[page.main]
run   = 'printf "a\nb\nc\n"'
check = true
exec  = 'printf "%s|%s|%s" "$SPOT_VALUES" "$SPOT_VALUE" "$SPOT_LABELS" > OUT'
`

func TestMenuTicks(t *testing.T) {
	m := openFed(t, checkMenu, nil, "")
	m.waitRows("a | b | c")
	if m.ticked() != "" {
		t.Errorf("before: %q", m.ticked())
	}
	m.press(gdk.KEY_Tab) // ticks a, moves to b
	m.press(gdk.KEY_Down, gdk.KEY_space)
	if m.ticked() != "2 ticked: a, c" {
		t.Errorf("%q", m.ticked())
	}
	m.search("b") // ticks stay while searching
	m.waitRows("b")
	m.press(gdk.KEY_Tab)
	m.search("")
	m.press(gdk.KEY_Up, gdk.KEY_Up, gdk.KEY_space) // unticks a
	if m.ticked() != "2 ticked: c, b" {
		t.Errorf("%q", m.ticked())
	}
	m.press(gdk.KEY_Return)
	m.ran("c\nb|a|c\nb")

	// Nothing ticked: the selected row alone.
	m = openFed(t, checkMenu, nil, "")
	m.waitRows("a | b | c")
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.ran("b|b|b")
}

func TestMenuTicksToAMod(t *testing.T) {
	mods := &menuMods{values: map[string]string{
		"m.rows": `[{"label":"one","key":"1"},{"label":"two","key":"-2"},{"label":"lines","key":"x\ny"}]`}}
	m := openFed(t, `
[page.main]
from  = "m.rows"
check = true
call  = "m.do"
`, mods, "")
	m.waitRows("one | two | lines")
	m.press(gdk.KEY_Tab, gdk.KEY_Tab, gdk.KEY_Return)
	if len(m.ended) != 0 || !strings.Contains(m.problem(), "dash") {
		t.Fatalf("a ticked key with a dash: %v %q", m.ended, m.problem())
	}
	m.press(gdk.KEY_Up, gdk.KEY_space, gdk.KEY_Down, gdk.KEY_space, gdk.KEY_Return) // one and lines
	if len(m.ended) != 0 || !strings.Contains(m.problem(), "more than one line") {
		t.Fatalf("a key of two lines among several: %v %q", m.ended, m.problem())
	}
	m.press(gdk.KEY_space, gdk.KEY_Up, gdk.KEY_Up, gdk.KEY_Return) // one alone
	if !pump(func() bool { return len(m.ended) == 1 }) || !strings.HasSuffix(mods.log(), "m.do(1)") {
		t.Errorf("%v %s", m.ended, mods.log())
	}
}

const liveMenu = `
[page.main]
run       = 'printf "%s-x\n%s-y\n" "$SPOT_QUERY" "$SPOT_QUERY"'
live      = true
min_chars = 2
delay     = 0
check     = true
exec      = 'printf "%s|%s" "$SPOT_VALUES" "$SPOT_QUERY" > OUT'
`

// A live page asks for what is typed; its rows are the answer, not filtered.
func TestMenuLivePage(t *testing.T) {
	m := openFed(t, liveMenu, nil, "")
	m.waitRows("")
	m.search("a") // shorter than min_chars
	m.waitRows("")
	m.search("ab")
	m.waitRows("ab-x | ab-y")
	m.press(gdk.KEY_Tab)
	m.search("q $(touch " + m.out + ".evil)")
	m.waitRows("q $(touch " + m.out + ".evil)-x | q $(touch " + m.out + ".evil)-y")
	m.search("cd")
	m.waitRows("cd-x | cd-y")
	m.press(gdk.KEY_Down, gdk.KEY_Tab)
	if m.ticked() != "2 ticked: ab-x, cd-y" {
		t.Errorf("%q", m.ticked())
	}
	m.press(gdk.KEY_Return)
	m.ran("ab-x\ncd-y|cd")
	if _, err := os.Stat(m.out + ".evil"); err == nil {
		t.Error("a query ran something")
	}
}

// A query typed over is given up: its rows never come.
func TestMenuLiveQueryTypedOver(t *testing.T) {
	m := openFed(t, `
[page.main]
run  = 'case "$SPOT_QUERY" in slow) sleep 1 ;; esac; printf "%s\n" "$SPOT_QUERY"'
live = true
delay = 0
exec = 'true'
`, nil, "")
	m.search("slow")
	m.search("fast")
	m.waitRows("fast")
	pump(func() bool { return false }) // the slow one would have answered by now
	m.waitRows("fast")
}

// ask on a live page: the pick, then the query.
func TestMenuLiveAsk(t *testing.T) {
	mods := &menuMods{answer: func(full string, args []string) string {
		return `["` + strings.Join(args, "+") + `"]`
	}}
	m := openFed(t, `
[page.main]
ask  = "m.find"
live = true
delay = 0
call = "m.pick"
`, mods, "")
	m.search("gtk")
	m.waitRows("+gtk")
	if !strings.Contains(mods.log(), "ask m.find(,gtk)") {
		t.Error(mods.log())
	}
}

// Enter before the rows of what is typed are here picks nothing, and the query
// is still asked: not a row of the query before, nor a written entry.
func TestMenuLiveEarlyEnter(t *testing.T) {
	m := openFed(t, `
[page.main]
run  = 'sleep 0.3; printf "%s-x\n" "$SPOT_QUERY"'
live = true
delay = 0
exec = 'printf "%s" "$SPOT_VALUE" > OUT'
[[page.main.entry]]
label = "written"
exec  = 'printf written > OUT'
`, nil, "")
	var s []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &s)
	s[0].SetText("ab")
	m.press(gdk.KEY_Return) // at once: GTK has not said it changed
	m.waitRows("ab-x | written")
	if len(m.ended) != 0 {
		t.Fatalf("an early Enter picked something: %v", m.ended)
	}
	s[0].SetText("a") // over: the rows shown are ab's
	m.press(gdk.KEY_Return)
	if len(m.ended) != 0 {
		t.Fatalf("Enter on the query before: %v", m.ended)
	}
	m.waitRows("a-x | written")
	m.press(gdk.KEY_Return)
	m.ran("a-x")
}

// Back through a written entry comes to the rows of the same pick.
func TestMenuBackKeepsThePick(t *testing.T) {
	m := openFed(t, `
[page.main]
run  = 'printf "node\n"'
then = "v"
[page.v]
run  = 'printf "%s-1\n" "$SPOT_PICKED"'
exec = 'true'
[[page.v.entry]]
label = "more"
page  = "more"
[[page.v.entry]]
label = "all"
exec  = 'printf "all of %s" "$SPOT_PICKED" > OUT'
[[page.more.entry]]
label = "x"
exec  = 'true'
`, nil, "")
	m.waitRows("node")
	m.press(gdk.KEY_Return)
	m.waitRows("node-1 | more | all")
	m.press(gdk.KEY_Down, gdk.KEY_Return)
	m.waitRows("x")
	m.press(gdk.KEY_BackSpace)
	m.waitRows("node-1 | more | all")
	m.press(gdk.KEY_Down, gdk.KEY_Down, gdk.KEY_Return)
	m.ran("all of node")
}

// A group page's one fetch is asked with no pick: it is every group's.
func TestMenuGroupAskHasNoPick(t *testing.T) {
	mods := &menuMods{values: map[string]string{"m.g": `["a","b"]`},
		answer: func(string, []string) string {
			return `[{"label":"in a","group":"a"},{"label":"in b","group":"b"}]`
		}}
	m := openFed(t, `
[page.main]
from = "m.g"
then = "h"
[page.h]
ask   = "m.hosts"
group = true
exec  = 'true'
`, mods, "")
	m.waitRows("a | b")
	m.press(gdk.KEY_Return)
	m.waitRows("in a")
	m.press(gdk.KEY_BackSpace, gdk.KEY_Down, gdk.KEY_Return)
	m.waitRows("in b")
	if !strings.Contains(mods.log(), "ask m.hosts()") || strings.Count(mods.log(), "ask") != 1 {
		t.Error(mods.log())
	}
}

// A switch row is not ticked.
func TestMenuSwitchRowsAreNotTicked(t *testing.T) {
	mods := &menuMods{values: map[string]string{"m.rows": `[{"label":"wifi","key":"w","state":true},{"label":"one","key":"1"}]`}}
	m := openFed(t, `
[page.main]
from  = "m.rows"
check = true
call  = "m.do"
`, mods, "")
	m.waitRows("wifi | one")
	m.press(gdk.KEY_space)
	if m.ticked() != "" {
		t.Errorf("a switch was ticked: %q", m.ticked())
	}
}

// A live query that failed is asked again when come back to from another
// query, not for a space typed after it (#72).
func TestMenuLiveFailedQueryAskedAgain(t *testing.T) {
	mods := &menuMods{answer: func(full string, args []string) string {
		if args[1] == "bad" {
			return `not rows`
		}
		return `["` + args[1] + `"]`
	}}
	m := openFed(t, `
[page.main]
ask  = "m.find"
live = true
delay = 0
call = "m.pick"
`, mods, "")
	m.search("bad ")
	if !pump(func() bool { return m.problem() != "" }) {
		t.Fatal("no failure said")
	}
	// The space taken off, as typing does (SetText would empty the entry first).
	var e []*gtk.SearchEntry
	find[*gtk.SearchEntry](m.d.root, &e)
	e[0].DeleteText(3, 4)
	pump(func() bool { return false })
	if n := strings.Count(mods.log(), "ask m.find(,bad)"); n != 1 {
		t.Errorf("a space asked again: %s", mods.log())
	}
	m.search("ok")
	m.waitRows("ok")
	m.search("bad")
	if !pump(func() bool { return strings.Count(mods.log(), "ask m.find(,bad)") == 2 }) {
		t.Errorf("not asked again: %s", mods.log())
	}
}
