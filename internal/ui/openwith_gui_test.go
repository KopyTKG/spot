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

// Headings of the list are never what is picked, and "set as default" moves the
// mark without closing.
func TestOpenWithList(t *testing.T) {
	gtk.Init()
	dir := t.TempDir()
	os.MkdirAll(dir+"/apps", 0o700)
	os.MkdirAll(dir+"/bin", 0o700)
	for _, id := range []string{"alpha", "beta", "gamma"} {
		types := ""
		if id != "gamma" {
			types = "text/plain;"
		}
		os.WriteFile(dir+"/apps/"+id+".desktop", []byte("[Desktop Entry]\nType=Application\nName="+id+"\nExec=true %f\nMimeType="+types+"\n"), 0o600)
	}
	os.WriteFile(dir+"/default", []byte("beta.desktop\n"), 0o600)
	os.WriteFile(dir+"/bin/xdg-mime", []byte("#!/bin/sh\ncat "+dir+"/default\n"), 0o700)
	cfg, err := config.ParseConfig([]byte("[apps]\nrank='mime'\npaths=['"+dir+"/apps']\n[actions]\nx=[{label='Default',key='ctrl+d',stay=true,exec='echo \"$SPOT_VALUE.desktop\" > "+dir+"/default'}]\n[[items]]\ntype='apps'\nid='a'\nactions='x'\n[submit]\nstdout='{a}'\n"), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + dir + "/bin:/usr/bin:/bin", "HOME=" + dir, "SPOT_TARGET=/x/f.txt", "SPOT_MIME=text/plain", "SPOT_MIME_DEFAULT=beta.desktop"}
	d := newDialog(cfg, env, dir, nil, nil)
	m := &openMenu{t: t, d: d}
	d.finish = func(r result) { m.ended = append(m.ended, r) }
	onScreen(t, d)
	var views []*gtk.ListView
	find[*gtk.ListView](d.root, &views)
	sel := views[0].Model().Cast().(*gtk.SingleSelection)
	at := func() string {
		return sel.SelectedItem().Cast().(*gtk.StringObject).String()
	}
	if at() != "beta" {
		t.Fatalf("starts on %q", at())
	}
	m.press(gdk.KEY_Down) // past "Recommended"
	if at() != "alpha" {
		t.Fatalf("down: %q", at())
	}
	m.press(gdk.KEY_Down) // past "Other applications"
	if at() != "gamma" {
		t.Fatalf("down: %q", at())
	}
	m.press(gdk.KEY_Up)
	m.key(gdk.KEY_d, gdk.ControlMask) // alpha is the default now
	if !pump(func() bool { return sel.Item(0).Cast().(*gtk.StringObject).String() == "alpha" }) {
		t.Fatal("not moved to the top")
	}
	var labels []*gtk.Label
	find[*gtk.Label](d.root, &labels)
	marked := false
	for _, l := range labels {
		marked = marked || l.Mapped() && strings.HasPrefix(l.Text(), "Default")
	}
	if !marked || len(m.ended) != 0 {
		t.Error("not said, or closed", marked, m.ended)
	}
	// The highlight went with the app it was on.
	if at() != "alpha" {
		t.Fatalf("highlight on %q", at())
	}
	m.press(gdk.KEY_Return)
	if got := d.out.String(); got != "alpha\n" {
		t.Errorf("printed %q", got)
	}
}
