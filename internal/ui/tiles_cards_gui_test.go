//go:build gui

package ui

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func drawPNG(t *testing.T, path string, w, h int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
}

// A card shows the picture the config's command names for its key, and its
// row's cells. A mod's row cannot name a picture, a wide picture does not make
// the tile wide, and a picture that changed shows on the next reading.
func TestCards(t *testing.T) {
	dir := t.TempDir()
	drawPNG(t, filepath.Join(dir, "a.png"), 3000, 40)
	rows, _ := json.Marshal([]map[string]any{
		{"label": "A", "key": "a", "cells": []string{"one", "two"}},
		{"label": "B", "key": "b; touch " + dir + "/pwned", "picture": dir + "/a.png", "cells": strings.Split("1 2 3 4 5 6 7 8 9 10", " ")},
		{"label": "C", "key": "-c"},
	})
	m := &fakeMods{values: map[string]string{"hypr.spaces": string(rows)}}
	log := filepath.Join(dir, "log")
	d, _ := jobDialog(t, "[[items]]\ntype='tiles'\nid='w'\nfrom='hypr.spaces'\nheight=50\npicture='''echo {key} >> "+log+"; test -f "+dir+"/{key}.png || { echo none >&2; exit 1; }; echo "+dir+"/{key}.png'''\n", m)
	present(t, d)
	var pics []*gtk.Picture
	find[*gtk.Picture](d.root, &pics)
	notes := allByClass(d.root, "spot-image-note")
	lists := allByClass(d.root, "spot-tile-lines")
	if len(pics) != 3 || len(notes) != 3 || len(lists) != 3 {
		t.Fatalf("%d pictures, %d lists", len(pics), len(lists))
	}
	text := func(w gtk.Widgetter) string { return w.(*gtk.Label).Text() }
	waitFor(t, "the picture of a and why there is none of the others", func() bool {
		return pics[0].Paintable() != nil && text(notes[1]) == "none" && strings.Contains(text(notes[2]), "dash")
	})
	if pics[1].Paintable() != nil {
		t.Error("a mod's row chose a picture")
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("a key was run by the shell")
	}
	if strings.Contains(read(log), "-c") {
		t.Error("a key like an option was given to the command")
	}
	if text(lists[0]) != "one\ntwo" || !strings.HasSuffix(text(lists[1]), "7\n+ 3 more") || gtk.BaseWidget(lists[2]).Visible() {
		t.Errorf("lists %q %q", text(lists[0]), text(lists[1]))
	}
	tile := gtk.BaseWidget(allByClass(d.root, "spot-tile")[0])
	if _, natural, _, _ := tile.Measure(gtk.OrientationHorizontal, -1); natural > 400 {
		t.Errorf("a wide picture makes a tile of %d px", natural)
	}
	was := pics[0].Paintable().IntrinsicWidth()
	drawPNG(t, filepath.Join(dir, "a.png"), 60, 40)
	d.onKey(gdk.KEY_F5, 0, nil)
	waitFor(t, "the changed picture", func() bool {
		p := pics[0].Paintable()
		return p != nil && p.IntrinsicWidth() == 60 && was == 3000
	})
}
