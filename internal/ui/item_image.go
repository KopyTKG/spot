package ui

import (
	"path/filepath"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
)

const imageHeight = 240

// pictureView shows a picture file, after the same checks as an application's
// icon: a plain file, of a size that is safe to decode. Anything else is said.
type pictureView struct {
	box     *gtk.Box
	picture *gtk.Picture
	note    *gtk.Label
}

func newPictureView(height int) *pictureView {
	if height <= 0 {
		height = imageHeight
	}
	v := &pictureView{box: gtk.NewBox(gtk.OrientationVertical, 4), picture: gtk.NewPicture(), note: gtk.NewLabel("")}
	v.box.AddCSSClass("spot-image")
	v.picture.SetCanShrink(true)
	v.picture.SetContentFit(gtk.ContentFitScaleDown)
	v.picture.SetSizeRequest(-1, height)
	v.note.AddCSSClass("spot-image-note")
	v.note.SetWrap(true)
	v.note.SetVisible(false)
	v.box.Append(v.picture)
	v.box.Append(v.note)
	return v
}

func (v *pictureView) say(why string) {
	v.picture.SetPaintable(nil)
	v.note.SetText(why)
	v.note.SetVisible(why != "")
}

// show loads path; "" shows nothing.
func (v *pictureView) show(path string) {
	switch {
	case path == "":
		v.say("")
	case !imageFits(path):
		v.say("cannot show " + filepath.Base(path))
	default:
		texture, err := gdk.NewTextureFromFilename(path)
		if err != nil {
			v.say(err.Error())
			return
		}
		v.note.SetVisible(false)
		v.picture.SetPaintable(texture)
	}
}

// picturePath is the file a name stands for: ~/ is the caller's home, and a
// relative name is looked for in from.
func picturePath(name, from, home string) string {
	switch {
	case name == "":
		return ""
	case strings.HasPrefix(name, "~/") && home != "":
		return filepath.Join(home, name[2:])
	case filepath.IsAbs(name):
		return name
	case from == "":
		return ""
	}
	return filepath.Join(from, name)
}

// image is a picture in the dialog: a file of the config, or the file a command
// names, asked again like a meter's number.
func (b *builder) image(item config.Item, row *gtk.Box) {
	v := newPictureView(item.Height)
	row.Append(v.box)
	home := b.envOf("HOME")
	current := ""
	b.imageValue = func() string { return current }
	if item.State == "" {
		current = picturePath(item.File, b.envOf("SPOT_CONFIG_DIR"), home)
		v.show(current)
		return
	}
	c := &control{b: b, item: item, strict: true}
	c.read = func(out string) (string, bool) {
		path := picturePath(config.LastLine(out), b.dir, home)
		return path, path != ""
	}
	c.show = func(path string) {
		current = path
		v.show(path) // anew each time: the file behind a name may have changed
	}
	c.busy = func(bool) {}
	c.unsure = func(unsure bool) {
		if unsure {
			current = ""
			v.say("…")
		}
	}
	c.unsure(true)
	b.refreshers = append(b.refreshers, c.refresh)
}
