//go:build gui

package ui

import (
	"os"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

// What a menu entry and a tile ask the shell for; the menu itself stays.
func TestOpenAsksTheShell(t *testing.T) {
	m := newOpenMenu(t, "[[page.main.entry]]\nlabel='A'\ndialog='a.toml'\n[[page.main.entry]]\nlabel='B'\ndialog='b.toml'\nconfirm='sure?'\n", "", nil)
	onScreen(t, m.d)
	var asked []string
	m.d.open = func(name string, failed func(error)) { asked = append(asked, name) }
	m.press(gdk.KEY_Return)
	if len(asked) != 1 || asked[0] != "a.toml" || len(m.ended) != 0 {
		t.Fatal(asked, m.ended)
	}
	m.press(gdk.KEY_Down, gdk.KEY_Return, gdk.KEY_Return) // asked, and cancelled
	if len(asked) != 1 {
		t.Fatal(asked)
	}
	m.press(gdk.KEY_Return, gdk.KEY_Down, gdk.KEY_Return)
	if len(asked) != 2 || asked[1] != "b.toml" {
		t.Fatal(asked)
	}

	cfg, err := config.ParseConfig([]byte("[[items]]\ntype='tiles'\nid='t'\ntiles=[{label='go',value='g',dialog='c.toml'}]\n"), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
	var ended []result
	d.finish = func(r result) { ended = append(ended, r) }
	d.open = func(name string, failed func(error)) { asked = append(asked, name) }
	var kids []*gtk.FlowBoxChild
	find[*gtk.FlowBoxChild](d.root, &kids)
	kids[0].Activate()
	if len(asked) != 3 || asked[2] != "c.toml" || len(ended) != 0 {
		t.Error(asked, ended)
	}
}

// A dialog that has to have a process of its own is started as one, and the
// menu entry or tile that opened it lets go of the screen at once: nothing is
// coming into its window (#87).
func TestOpenInItsOwnProcessLetsGo(t *testing.T) {
	var started []string
	old := detached
	detached = func(_ shell.Check, cmd string, _ []string, _ string, _ ...string) (func(), error) {
		started = append(started, cmd)
		return func() {}, nil
	}
	t.Cleanup(func() { detached = old })
	ownProcess := func(name string, failed func(error)) { failed(scheduler.ErrOwnProcess) }

	for _, open := range []func(string, func(error)){ownProcess, nil} {
		m := newOpenMenu(t, "[[page.main.entry]]\nlabel='A'\ndialog='a.toml'\n", "", nil)
		onScreen(t, m.d)
		m.d.open = open
		m.press(gdk.KEY_Return)
		if len(m.ended) != 1 || m.ended[0].then != thenNothing || !m.ended[0].submitted {
			t.Errorf("a menu entry ended %+v", m.ended)
		}

		cfg, err := config.ParseConfig([]byte("[[items]]\ntype='tiles'\nid='t'\ntiles=[{label='go',value='g',dialog='c.toml'}]\n"), func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatal(err)
		}
		d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
		var ended []result
		d.finish = func(r result) { ended = append(ended, r) }
		d.open = open
		var kids []*gtk.FlowBoxChild
		find[*gtk.FlowBoxChild](d.root, &kids)
		kids[0].Activate()
		if len(ended) != 1 || ended[0].then != thenNothing || !ended[0].submitted {
			t.Errorf("a tile ended %+v", ended)
		}
	}
	if len(started) != 4 || !strings.HasSuffix(started[0], "a.toml'") || !strings.HasSuffix(started[1], "c.toml'") ||
		!strings.HasSuffix(started[2], "a.toml'") || !strings.HasSuffix(started[3], "c.toml'") {
		t.Errorf("started %q", started)
	}
}
