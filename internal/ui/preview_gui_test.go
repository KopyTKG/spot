//go:build gui

package ui

import (
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/KopyTKG/spot/internal/config"
)

func labelWith(d *dialog, class string) string {
	var labels []*gtk.Label
	find[*gtk.Label](d.root, &labels)
	for _, l := range labels {
		if l.HasCSSClass(class) {
			return l.Text()
		}
	}
	return "no label"
}

func TestPreviewFollowsTheSelection(t *testing.T) {
	dir := t.TempDir()
	m, _ := actionDialog(t, "[[items]]\ntype='list'\nid='l'\nstdin=true\npreview='''printf 'row=%s \\033[31mred\\033[0m\\a' \"$SPOT_VALUE\"; echo \"$SPOT_VALUE\" >> "+dir+"/ran'''\n",
		"one", "$(touch "+dir+"/PWNED)", "--force", "four")
	want := func(text string) {
		t.Helper()
		if !pump(func() bool { return labelWith(m.d, "spot-preview-text") == text }) {
			t.Fatalf("preview %q, want %q", labelWith(m.d, "spot-preview-text"), text)
		}
	}
	want("row=one red")
	m.d.onKey(gdk.KEY_Down, 0, nil)
	want("row=$(touch " + dir + "/PWNED) red")
	if _, err := os.Stat(dir + "/PWNED"); err == nil {
		t.Fatal("the row was run")
	}
	m.d.onKey(gdk.KEY_Down, 0, nil)
	want("no preview: the row starts with a dash")
	// Moving fast runs only what the selection rests on.
	os.Remove(dir + "/ran")
	m.d.onKey(gdk.KEY_Up, 0, nil)
	m.d.onKey(gdk.KEY_Up, 0, nil)
	m.d.onKey(gdk.KEY_Down, 0, nil)
	m.d.onKey(gdk.KEY_Down, 0, nil)
	m.d.onKey(gdk.KEY_Down, 0, nil)
	want("row=four red")
	if got := logged(dir + "/ran"); got != "four\n" {
		t.Errorf("ran for %q", got)
	}
}

func TestPreviewLimits(t *testing.T) {
	if got := plainText("a\x1b]0;title\x07b\x00c\u009bd\te\n"); got != "abcd\te\n" {
		t.Errorf("%q", got)
	}
	if got := plainText(strings.Repeat("x", previewMost+100)); len(got) > previewMost+8 {
		t.Error(len(got))
	}
	m, _ := actionDialog(t, "[[items]]\ntype='list'\nid='l'\nstdin=true\ntimeout=300\npreview='sleep 30'\n", "a")
	if !pump(func() bool { return strings.Contains(labelWith(m.d, "spot-preview-text"), "too long") }) {
		t.Error(labelWith(m.d, "spot-preview-text"))
	}
	m, _ = actionDialog(t, "[[items]]\ntype='list'\nid='l'\nstdin=true\npreview='echo why >&2; exit 2'\n", "a")
	if !pump(func() bool { return labelWith(m.d, "spot-preview-text") == "why" }) {
		t.Error(labelWith(m.d, "spot-preview-text"))
	}
}

func TestImageItem(t *testing.T) {
	gtk.Init()
	dir := t.TempDir()
	write := func(name string, w int) {
		f, err := os.Create(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, image.NewGray(image.Rect(0, 0, w, 10))); err != nil {
			t.Fatal(err)
		}
	}
	write("a.png", 20)
	os.WriteFile(dir+"/name", []byte("a.png\n"), 0o600)
	os.WriteFile(dir+"/not.png", []byte("not a picture"), 0o600)
	os.WriteFile(dir+"/huge.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100000" height="100000"/>`), 0o600)
	cfg, err := config.ParseConfig([]byte("[[items]]\ntype='image'\nid='i'\nstate='cat "+dir+"/name'\n[[items]]\ntype='button'\nid='b'\nlabel='again'\nexec='true'\n"), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	d := newDialog(cfg, os.Environ(), dir, nil, nil)
	d.finish = func(result) {}
	var pictures []*gtk.Picture
	find[*gtk.Picture](d.root, &pictures)
	shows := func() bool { return pictures[0].Paintable() != nil }
	if !pump(shows) {
		t.Fatal("not shown", labelWith(d, "spot-image-note"))
	}
	for _, bad := range []string{"not.png", "huge.svg", "gone.png", "/dev/zero"} {
		os.WriteFile(dir+"/name", []byte(bad), 0o600)
		d.resumed() // read again
		if !pump(func() bool { return !shows() && strings.HasPrefix(labelWith(d, "spot-image-note"), "cannot show") }) {
			t.Errorf("%s: shown=%v %q", bad, shows(), labelWith(d, "spot-image-note"))
		}
		settle(100 * time.Millisecond)
	}
	for _, bad := range []string{"type='image'", "type='image'\nfile='a'\nstate='b'", "type='image'\nfrom='m.x'", "type='list'\nfile='x'", "type='field'\npreview='x'", "type='list'\nmulti=true\npreview='x'", "type='list'\npreview_width=3"} {
		if _, err := config.ParseConfig([]byte("[[items]]\nid='x'\n"+bad), func(string) (string, bool) { return "", false }); err == nil {
			t.Error(bad)
		}
	}
}

func TestCollapsibleOpensAtDefault(t *testing.T) {
	for _, def := range []string{"B", "two"} {
		m, _ := actionDialog(t, "[[items]]\ntype='collapsible'\ngrouped=true\nitems=['l']\n[[items]]\ntype='list'\nid='l'\nstdin=true\ndefault='"+def+"'\n[submit]\nstdout='{l}'\n",
			"A\tone", "B\ttwo", "B\tthree")
		var views []*gtk.ListView
		find[*gtk.ListView](m.d.root, &views)
		sel := views[0].Model().Cast().(*gtk.SingleSelection)
		on := sel.SelectedItem().Cast().(*gtk.StringObject).String()
		if sel.NItems() != 4 || !strings.Contains(on, def) {
			t.Errorf("default %s: %d lines, on %q", def, sel.NItems(), on)
		}
	}
}
