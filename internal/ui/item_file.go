package ui

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gio/v2"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/KopyTKG/spot/internal/config"
)

// clock is the time, without a process started for it.
func (b *builder) clock(item config.Item, row *gtk.Box) {
	format := item.Format
	if format == "" {
		format = "%H:%M"
	}
	label := gtk.NewLabel("")
	label.AddCSSClass("spot-clock")
	wrapAnywhere(label) // a long format
	row.Append(label)
	said := ""
	tick := func() bool {
		if now := glib.NewDateTimeNowLocal().Format(format); now != said {
			said = now
			label.SetText(now)
		}
		return true
	}
	tick()
	b.shown = func() string { return said }
	timer := coreglib.TimeoutAdd(1000, tick)
	b.d.hooks = append(b.d.hooks, func() { coreglib.SourceRemove(timer) })
}

var pictureExtensions = []string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg"}

// fileText is the start of a plain file, made safe to show. A pipe or a device
// is not read: it could stop the dialog, or never end.
func fileText(path string) (string, bool) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	data, err := io.ReadAll(io.LimitReader(f, previewMost+1))
	if err != nil || bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return plainText(strings.TrimRight(string(data), "\n")), true
}

// file shows what a file holds, text or a picture, and again when it changes.
func (b *builder) file(item config.Item, row *gtk.Box) {
	height := item.Height
	if height <= 0 {
		height = imageHeight
	}
	text := gtk.NewLabel("")
	text.AddCSSClass("spot-preview-text")
	text.SetXAlign(0)
	text.SetYAlign(0)
	text.SetWrap(true)
	text.SetWrapMode(pango.WrapWordChar)
	text.SetMaxWidthChars(20)
	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetSizeRequest(-1, height)
	scroll.SetChild(text)
	picture := newPictureView(height)
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	box.AddCSSClass("spot-file")
	box.Append(scroll)
	box.Append(picture.box)
	row.Append(box)

	path := ""
	var stop context.CancelFunc
	show := func() {
		image := slices.Contains(pictureExtensions, strings.ToLower(filepath.Ext(path)))
		scroll.SetVisible(!image)
		picture.box.SetVisible(image)
		if image {
			picture.show(path)
			return
		}
		s, ok := fileText(path)
		if !ok && path != "" {
			s = "cannot show " + filepath.Base(path)
		}
		text.SetText(s)
	}
	unwatch := func() {
		if stop != nil {
			stop()
			stop = nil
		}
	}
	watch := func(next string) {
		if next == path && stop != nil {
			return // already watched: a change is told
		}
		unwatch()
		path = next
		show()
		if path == "" {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		monitor, err := gio.NewFileForPath(path).MonitorFile(ctx, gio.FileMonitorWatchMoves)
		if err != nil {
			cancel()
			return
		}
		m := gio.BaseFileMonitor(monitor)
		m.ConnectChanged(func(_, _ gio.Filer, _ gio.FileMonitorEvent) {
			if !b.d.done {
				show()
			}
		})
		stop = func() { m.Cancel(); cancel() }
	}
	b.d.hooks = append(b.d.hooks, unwatch)
	b.shown = func() string { return path }

	home := b.envOf("HOME")
	if item.State == "" {
		watch(picturePath(item.File, b.envOf("SPOT_CONFIG_DIR"), home))
		return
	}
	c := &control{b: b, item: item, strict: true}
	c.read = func(out string) (string, bool) {
		p := picturePath(config.LastLine(out), b.dir, home)
		return p, p != ""
	}
	c.show = watch
	c.busy = func(bool) {}
	c.unsure = func(unsure bool) {
		if unsure {
			watch("")
		}
	}
	b.keepRead(c)
}
