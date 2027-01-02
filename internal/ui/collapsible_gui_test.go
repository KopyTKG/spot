//go:build gui

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/protocol"
	"github.com/KopyTKG/spot/internal/scheduler"
)

const foldCfg = `
[[items]]
type  = "collapsible"
label = "More"
items = ["name"]
[[items]]
type = "field"
id   = "name"
default = "x"
[submit]
stdout = "{name}"
`

// A header opens and closes what is under it, and is left as it was the next time.
func TestCollapsibleOpensClosesAndRemembers(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	d, _ := actionDialog(t, foldCfg)
	head := widgetByClass(d.d.root, "spot-fold-header").(*gtk.Button)
	body := widgetByClass(d.d.root, "spot-fold-body").(*gtk.Box)
	if body.Visible() {
		t.Fatal("open without being told")
	}
	press := func(k uint) { d.d.onKey(k, 0, gtk.BaseWidget(d.d.root).Root().Focus()) }
	head.GrabFocus()
	press(gdk.KEY_Return)
	if !body.Visible() || len(d.ended) != 0 {
		t.Fatalf("Enter: visible %v, ended %v", body.Visible(), d.ended)
	}
	press(gdk.KEY_Left)
	if body.Visible() {
		t.Fatal("Left did not close")
	}
	press(gdk.KEY_Right)
	press(gdk.KEY_Down)
	var field []*gtk.Entry
	find[*gtk.Entry](body, &field)
	if len(field) != 1 || gtk.BaseWidget(d.d.root).Root().Focus() == nil || !within(gtk.BaseWidget(d.d.root).Root().Focus(), field[0]) {
		t.Errorf("Down from an open header went to %T", gtk.BaseWidget(d.d.root).Root().Focus())
	}
	again, _ := actionDialog(t, foldCfg)
	if !widgetByClass(again.d.root, "spot-fold-body").(*gtk.Box).Visible() {
		t.Error("not remembered as open")
	}
}

// Grouped tiles are a block per group, with one picked tile among them all.
func TestGroupedTiles(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	rows := filepath.Join(t.TempDir(), "rows")
	if err := os.WriteFile(rows, []byte("A\tone\t1\nA\ttwo\t2\nB\tthree\t3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, _ := jobDialog(t, "[[items]]\ntype='collapsible'\ngrouped=true\nopen=true\nitems=['t']\n"+
		"[[items]]\ntype='tiles'\nid='t'\ndefault='3'\nrun='cat "+rows+"'\n[submit]\nstdout='{t}'\n", nil)
	var flows []*gtk.FlowBox
	find[*gtk.FlowBox](d.root, &flows)
	if len(flows) != 2 {
		t.Fatalf("%d blocks", len(flows))
	}
	picked := func() (n int) {
		for _, f := range flows {
			n += len(f.SelectedChildren())
		}
		return n
	}
	if picked() != 1 || len(flows[1].SelectedChildren()) != 1 {
		t.Fatalf("at the start: %d picked", picked())
	}
	flows[0].SelectChild(flows[0].ChildAtIndex(1))
	if picked() != 1 || len(flows[0].SelectedChildren()) != 1 {
		t.Fatalf("after a pick: %d picked", picked())
	}

	// The keyboard goes from header to tiles and on, past a closed block.
	on := func() string {
		switch w := d.root.Root().Focus().(type) {
		case *gtk.FlowBoxChild:
			return w.Child().(*gtk.Box).FirstChild().(*gtk.Image).NextSibling().(*gtk.Label).Text()
		case *gtk.Button:
			return w.Child().(*gtk.Label).Text()
		default:
			return fmt.Sprintf("%T", w)
		}
	}
	win := gtk.NewWindow()
	win.SetChild(d.root)
	win.Present()
	t.Cleanup(win.Destroy)
	settle(200 * time.Millisecond)
	press := func(k uint, want string) {
		d.onKey(k, 0, win.Focus())
		settle(50 * time.Millisecond)
		if got := on(); got != want {
			t.Fatalf("after %s: on %q, want %q", gdk.KeyvalName(k), got, want)
		}
	}
	flows[0].ChildAtIndex(0).GrabFocus()
	press(gdk.KEY_Up, "▾ A  (2)")
	press(gdk.KEY_Left, "▸ A  (2)")
	press(gdk.KEY_Down, "▾ B  (1)")
	press(gdk.KEY_Down, "three")
	press(gdk.KEY_Up, "▾ B  (1)")
	press(gdk.KEY_Up, "▸ A  (2)")
}

// What is opened is there again the next time, for a dialog read from its file.
func TestCollapsibleRemembersByItsFile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "d.toml")
	if err := os.WriteFile(path, []byte(foldCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	open := func() *dialog {
		j, err := scheduler.BuildJob(protocol.Request{Op: protocol.OpShow, Config: path, Env: os.Environ(), Dir: t.TempDir()}, nil)
		if err != nil {
			t.Fatal(err)
		}
		d := newDialog(j.Cfg, j.Env, j.Dir, nil, nil)
		t.Cleanup(d.release)
		return d
	}
	d := open()
	win := onScreen(t, d)
	widgetByClass(d.root, "spot-fold-header").(*gtk.Button).GrabFocus()
	d.onKey(gdk.KEY_Right, 0, win.Focus())
	if !widgetByClass(open().root, "spot-fold-body").(*gtk.Box).Visible() {
		t.Error("not remembered as open")
	}
}

// Grouped tiles with no rows choose nothing; rows that come later get their
// blocks, in a tab too, and the dialog starts on a tile, not a header.
func TestGroupedTilesLaterAndFocus(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	rows := filepath.Join(t.TempDir(), "rows")
	put := func(text string) {
		if err := os.WriteFile(rows, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("")
	toml := "[[items]]\ntype='tabs'\nid='tb'\nitems=['box','o']\n" +
		"[[items]]\ntype='collapsible'\nid='box'\nlabel='Box'\ngrouped=true\nopen=true\nitems=['t']\n" +
		"[[items]]\ntype='field'\nid='o'\n" +
		"[[items]]\ntype='tiles'\nid='t'\nrefresh=500\nrun='cat " + rows + "'\n[submit]\nstdout='{t}'\n"
	alone, closed := jobDialog(t, strings.Replace(toml, "items=['box','o']", "items=['o']", 1), nil)
	alone.onKey(gdk.KEY_Return, 0, nil)
	if len(*closed) != 0 {
		t.Fatalf("Enter with no rows: %v, %q", *closed, alone.out.String())
	}
	d, _ := jobDialog(t, toml, nil)
	win := gtk.NewWindow()
	win.SetChild(d.root)
	win.Present()
	t.Cleanup(win.Destroy)
	settle(200 * time.Millisecond)
	put("A\tone\t1\nonly\t\nB\ttwo\t2\n\tfree\t0\n")
	settle(1200 * time.Millisecond)
	var flows []*gtk.FlowBox
	find[*gtk.FlowBox](d.root, &flows)
	if len(flows) != 3 { // the line with only a group is no tile
		t.Fatalf("%d blocks", len(flows))
	}
	if got := d.root.Root().Focus(); got == nil {
		t.Log("no focus after the rows came")
	}
	late, sent := jobDialog(t, toml, nil)
	put("A\tone\t1\nB\ttwo\t2\nC\tthree\t3\n")
	w3 := gtk.NewWindow()
	w3.SetChild(late.root)
	w3.Present()
	t.Cleanup(w3.Destroy)
	settle(1200 * time.Millisecond)
	late.onKey(gdk.KEY_Return, 0, nil)
	if len(*sent) != 1 || !strings.Contains(late.out.String(), "1") {
		t.Errorf("after a group came: %v %q", *sent, late.out.String())
	}
	again, _ := jobDialog(t, toml, nil)
	w2 := gtk.NewWindow()
	w2.SetChild(again.root)
	w2.Present()
	t.Cleanup(w2.Destroy)
	again.focusFirst()
	settle(200 * time.Millisecond)
	if _, ok := w2.Focus().(*gtk.FlowBoxChild); !ok {
		t.Errorf("the dialog starts on %T", w2.Focus())
	}
}
