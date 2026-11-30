//go:build gui

package ui

import (
	"os"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/protocol"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
)

// A list filled by a command's lines: shown, picked, and printed.
func TestListFromACommandsLines(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	dir := t.TempDir()
	open := func(toml string) (*dialog, *[]result) {
		os.WriteFile(dir+"/d.toml", []byte(toml), 0o600)
		j, err := scheduler.BuildJob(protocol.Request{Config: dir + "/d.toml", Env: os.Environ(), Dir: dir}, nil)
		if err != nil {
			t.Fatal(err)
		}
		d := newDialog(j.Cfg, j.Env, j.Dir, nil, nil)
		var ended []result
		d.finish = func(r result) { ended = append(ended, r) }
		return d, &ended
	}
	d, ended := open("[[items]]\ntype='list'\nid='l'\nrun='printf \"alpha\\nbeta\\n\"'\n[submit]\nstdout='{l}'\n")
	d.onKey(gdk.KEY_Down, 0, nil)
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "beta\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
	// Why there are no rows is said in the dialog.
	d, _ = open("[[items]]\ntype='list'\nid='l'\nrun='echo nothing-here >&2; exit 1'\n")
	if got := (&openMenu{t: t, d: d}).problem(); !strings.Contains(got, "nothing-here") {
		t.Errorf("%q", got)
	}
}
