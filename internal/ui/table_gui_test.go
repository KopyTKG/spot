//go:build gui

package ui

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

const tableCfg = "[[items]]\ntype='list'\nid='p'\nheaders=['Port','Proto','Process']\n" +
	`options=["443\ttcp\tnginx","22\ttcp\tsshd","53\tudp\tsystemd-resolved"]` + "\n[submit]\nstdout='{p}'\n"

// cellTexts is what the cells of the rows on screen say, row by row.
func cellTexts(d *dialog) (rows [][]string, head []string) {
	for _, w := range allByClass(d.root, "spot-cells") {
		if !gtk.BaseWidget(w).Visible() { // what the table measures with
			continue
		}
		var cells []string
		for c := gtk.BaseWidget(w).FirstChild(); c != nil; c = gtk.BaseWidget(c).NextSibling() {
			if l, ok := c.(*gtk.Label); ok {
				cells = append(cells, l.Text())
			}
		}
		if gtk.BaseWidget(gtk.BaseWidget(w).Parent()).HasCSSClass("spot-table-header") {
			head = cells
		} else {
			rows = append(rows, cells)
		}
	}
	return
}

// Rows are cells under a header; the value is the first column; Alt+2 sorts
// by the second, again the other way, a third time as they came; the selected
// row stays selected.
func TestATable(t *testing.T) {
	d, ended := guiDialog(t, tableCfg, nil, os.Environ())
	onScreen(t, d)
	rows, head := cellTexts(d)
	if !slices.Equal(head, []string{"Port", "Proto", "Process"}) || len(rows) != 3 || !slices.Equal(rows[0], []string{"443", "tcp", "nginx"}) {
		t.Fatalf("head %q rows %q", head, rows)
	}
	d.onKey(gdk.KEY_Down, 0, nil) // 22
	order := func() string { lines, _, _ := listLines(t, d); return strings.Join(lines, "|") }
	d.onKey(gdk.KEY_1, gdk.AltMask, nil)
	if got := order(); got != "22\ttcp\tsshd|53\tudp\tsystemd-resolved|443\ttcp\tnginx" {
		t.Errorf("by port: %q", got)
	}
	if _, head = cellTexts(d); head[0] != "Port ▲" {
		t.Errorf("%q", head)
	}
	if _, sel, _ := listLines(t, d); sel.Selected() != 0 {
		t.Errorf("selected %d, not 22", sel.Selected())
	}
	d.onKey(gdk.KEY_1, gdk.AltMask, nil)
	if got := order(); !strings.HasPrefix(got, "443") {
		t.Errorf("by port, down: %q", got)
	}
	d.onKey(gdk.KEY_1, gdk.AltMask, nil)
	if got := order(); !strings.HasPrefix(got, "443\ttcp\tnginx|22") {
		t.Errorf("as they came: %q", got)
	}
	if d.onKey(gdk.KEY_4, gdk.AltMask, nil) {
		t.Error("Alt+4 took a column there is not")
	}
	d.onKey(gdk.KEY_Return, 0, nil)
	if len(*ended) != 1 || d.out.String() != "22\n" {
		t.Errorf("%v %q", *ended, d.out.String())
	}
}

// The header's cells start where the rows' cells do, a tick box and padding
// before them or not; the columns line up.
func TestATableLinesUp(t *testing.T) {
	for _, extra := range []string{"", "check=true\n"} {
		d, _ := guiDialog(t, strings.Replace(tableCfg, "[[items]]\n", "[[items]]\n"+extra, 1), nil, os.Environ())
		win := onScreen(t, d)
		settle(300 * 1e6)
		var heads, cells []*gtk.Label
		for _, w := range allByClass(d.root, "spot-cell") {
			l := w.(*gtk.Label)
			if !l.Mapped() {
				continue
			}
			if l.HasCSSClass("spot-table-head") {
				heads = append(heads, l)
			} else if len(cells) < 3 {
				cells = append(cells, l)
			}
		}
		// The test display lays the window out once: where the header goes is
		// where it is plus what its spacer asks for now.
		spacer := gtk.BaseWidget(widgetByClass(d.root, "spot-table-header")).FirstChild()
		asked, _ := gtk.BaseWidget(spacer).SizeRequest()
		moved := float64(asked - gtk.BaseWidget(spacer).Width())
		for i := range heads {
			hx, _, _ := gtk.BaseWidget(heads[i]).TranslateCoordinates(win, 0, 0)
			hx += moved
			cx, _, _ := gtk.BaseWidget(cells[i]).TranslateCoordinates(win, 0, 0)
			if hx != cx || i < 2 && heads[i].Width() != cells[i].Width() {
				t.Errorf("%q column %d: header at %v (%d wide), cells at %v (%d wide)", extra, i, hx, heads[i].Width(), cx, cells[i].Width())
			}
		}
		if !cells[0].HasCSSClass("spot-cell") || cells[0].XAlign() != 1 {
			t.Errorf("%q: a column of numbers is aligned right", extra)
		}
	}
}

// Switch rows of a mod keep working with headers: the switch after the cells.
func TestATableOfSwitches(t *testing.T) {
	m := &fakeMods{values: map[string]string{"svc.list": `[{"cells":["ssh","sshd.service"],"key":"sshd","state":false}]`}}
	m.onCall = func(f *fakeMods, args []string) {
		f.values["svc.list"] = `[{"cells":["ssh","sshd.service"],"key":"sshd","state":true}]`
	}
	d, _ := modDialog(t, "[[items]]\ntype='list'\nid='s'\nheaders=['Name','Unit']\nfrom='svc.list'\ncall='svc.set'\n", m)
	onScreen(t, d)
	if rows, _ := cellTexts(d); len(rows) != 1 || !slices.Equal(rows[0], []string{"ssh", "sshd.service"}) {
		t.Fatalf("%q", rows)
	}
	d.onKey(gdk.KEY_Return, 0, nil)
	waitFor(t, "the request", func() bool { return m.made() == "svc.set(sshd,true)" })
	waitFor(t, "on", func() bool { return len(allByClass(d.root, "spot-on")) == 1 })
}

// A closed dialog with a table is freed: the rows it keeps and its timer go.
func TestTablesAreFreed(t *testing.T) {
	gtk.Init()
	var refs []*coreglib.WeakRef[*gtk.Box]
	for range 20 {
		d, _ := guiDialog(t, tableCfg, nil, os.Environ())
		win := gtk.NewWindow()
		win.SetChild(d.root)
		win.Present()
		pump(func() bool { return d.root.Mapped() })
		settle(100 * time.Millisecond)
		win.SetChild(nil)
		win.Destroy()
		refs = append(refs, coreglib.NewWeakRef(d.root))
		d.release()
	}
	collect()
	settle(100 * time.Millisecond)
	collect()
	alive := 0
	for _, r := range refs {
		if r.Get() != nil {
			alive++
		}
	}
	if alive != 0 {
		t.Errorf("%d of 20 closed tables are still alive", alive)
	}
}

// Rows that share a first column stay apart: sorting moves the one selected
// or picked, not every row with its port.
func TestATableOfRowsAlike(t *testing.T) {
	cfg := "[[items]]\ntype='list'\nid='p'\nheaders=['Port','Proto']\nMULTI" +
		`options=["53\ttcp","53\tudp","22\ttcp"]` + "\n[submit]\nstdout='{p}'\n"
	d, _ := guiDialog(t, strings.Replace(cfg, "MULTI", "", 1), nil, os.Environ())
	d.onKey(gdk.KEY_Down, 0, nil) // 53 udp
	d.onKey(gdk.KEY_2, gdk.AltMask, nil)
	lines, sel, _ := listLines(t, d)
	if lines[sel.Selected()] != "53\tudp" {
		t.Errorf("selected %q of %q", lines[sel.Selected()], lines)
	}
	d, _ = guiDialog(t, strings.Replace(cfg, "MULTI", "multi=true\n", 1), nil, os.Environ())
	lv := widgetByClass(d.root, "spot-list").(*gtk.ListView)
	ms := lv.Model().Cast().(*gtk.MultiSelection)
	ms.SelectItem(0, true) // 53 tcp
	d.onKey(gdk.KEY_2, gdk.AltMask, nil)
	var picked []string
	for i := uint(0); i < ms.NItems(); i++ {
		if ms.IsSelected(i) {
			picked = append(picked, ms.Item(i).Cast().(*gtk.StringObject).String())
		}
	}
	if !slices.Equal(picked, []string{"53\ttcp"}) {
		t.Errorf("picked %q", picked)
	}
}
