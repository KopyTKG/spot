//go:build gui

package ui

import (
	"os"
	"slices"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

func TestCurrentDefaultBadgesTheStartingTile(t *testing.T) {
	gtk.Init()
	if gdk.DisplayGetDefault() == nil {
		t.Skip("no display")
	}
	active := func(toml string) (out []int) {
		cfg, err := config.ParseConfig([]byte(toml), func(string) (string, bool) { return "", false })
		if err != nil {
			t.Fatal(err)
		}
		d := newDialog(cfg, os.Environ(), t.TempDir(), nil, nil)
		var kids []*gtk.FlowBoxChild
		find[*gtk.FlowBoxChild](d.root, &kids)
		for i, k := range kids {
			if k.HasCSSClass("spot-active") {
				out = append(out, i)
			}
		}
		return out
	}
	const head = "[[items]]\ntype='tiles'\nid='t'\ncurrent='default'\n"
	if got := active(head + "default='b'\ntiles=[{value='a'},{value='b'}]\n"); !slices.Equal(got, []int{1}) {
		t.Error(got)
	}
	if got := active(head + "tiles=[{value='a'},{value='b'}]\n"); len(got) != 0 {
		t.Error("no default, no badge", got)
	}
	if got := active(head + "default='a'\ntiles=[{value='a'},{value='default'}]\n"); !slices.Equal(got, []int{1}) {
		t.Error("a tile of that value is meant itself", got)
	}
}
