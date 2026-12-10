//go:build gui

package ui

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// A mod's switch row whose call fails shows again what the mod last said at
// once, not only once the rows are read again, which may never come.
func TestAFailedModSwitchGoesBack(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	cfg, err := config.ParseConfig([]byte("[page.main]\nfrom='m.rows'\ncall='m.set'\n"), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	mods := &menuMods{values: map[string]string{"m.rows": `[{"label":"Lamp","key":"lamp","state":false}]`}}
	d := newMenu(cfg, "/tmp/menu.toml", "", os.Environ(), t.TempDir(), nil, mods)
	m := &openMenu{t: t, d: d}
	d.finish = func(r result) { m.ended = append(m.ended, r) }
	onScreen(t, d)
	if !pump(func() bool { return m.selectedRow() == "Lamp" }) {
		t.Fatal(m.selectedRow())
	}
	mods.fail = errors.New("the lamp is gone")
	mods.slow = make(chan struct{}) // asked again, the mod does not answer
	defer close(mods.slow)
	m.press(gdk.KEY_Return)
	off := func() bool {
		for _, w := range allByClass(d.root, "spot-menu-switch") {
			if sw, ok := w.(*gtk.Switch); ok && !sw.Active() {
				return true
			}
		}
		return false
	}
	if !pump(func() bool {
		return strings.Contains(mods.log(), "m.set(lamp,true)") && strings.Contains(m.problem(), "gone")
	}) {
		t.Fatal(mods.log(), m.problem())
	}
	if !pump(off) {
		t.Error("the row does not show off again")
	}
}
