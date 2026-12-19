package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/config"
)

// A card is a tile with more in it: a picture a command of the config names, and
// a short list, the cells of its row. Rows never name a picture themselves:
// they may be a mod's, which must not choose what file is read (S31).

const (
	cardHeight = 120 // px of the picture, unless the item says
	cardWidth  = 120 // px it takes at least
	cardLines  = 8   // of the list shown; the rest are counted
)

// cardPicture is the picture of one place. stamp is what it shows, so that only
// a file that changed is read again.
type cardPicture struct {
	view  *pictureView
	stamp string
}

func newCardPicture(height int) (*cardPicture, gtk.Widgetter) {
	if height <= 0 {
		height = cardHeight
	}
	c := &cardPicture{view: newPictureView(height)}
	c.view.box.AddCSSClass("spot-tile-picture")
	// A picture asks for its full width; the tile must not become that wide.
	frame := gtk.NewScrolledWindow()
	frame.SetPolicy(gtk.PolicyNever, gtk.PolicyNever)
	frame.SetSizeRequest(cardWidth, height)
	frame.SetCanTarget(false) // the tile takes the click
	frame.SetFocusable(false)
	frame.SetChild(c.view.box)
	return c, frame
}

// pictured is what the command said for a tile: a file, or why there is none.
type pictured struct{ path, why string }

func (c *cardPicture) show(p pictured) {
	stamp := p.path + "\x00" + p.why
	if st, err := os.Stat(p.path); err == nil {
		stamp += fmt.Sprint("\x00", st.Size(), st.ModTime().UnixNano())
	}
	if stamp == c.stamp {
		return
	}
	c.stamp = stamp
	if p.path == "" {
		c.view.say(p.why)
		return
	}
	c.view.show(p.path)
}

func newCardList() *gtk.Label {
	l := gtk.NewLabel("")
	l.AddCSSClass("spot-tile-lines")
	l.SetXAlign(0)
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetMaxWidthChars(24)
	l.SetVisible(false)
	return l
}

func cardText(cells []string) string {
	if n := len(cells) - cardLines; n > 0 {
		cells = append(append([]string{}, cells[:cardLines-1]...), fmt.Sprintf("+ %d more", n+1))
	}
	return strings.Join(cells, "\n")
}

// readPictures asks the command for the picture of each tile, one after the
// other. Asked again meanwhile, it starts over once this round is done.
func (r *rowTiles) readPictures() {
	if r.item.Picture == "" {
		return
	}
	if r.picturing {
		r.pictureAgain = true
		return
	}
	r.picturing = true
	keys := r.keys()
	var next func(i int)
	next = func(i int) {
		if i == len(keys) {
			r.picturing = false
			if r.pictureAgain {
				r.pictureAgain = false
				r.readPictures()
			}
			return
		}
		key := keys[i]
		if strings.HasPrefix(key, "-") && !r.item.AllowLeadingDash {
			r.pictured(key, pictured{why: "no picture: the key starts with a dash"})
			next(i + 1)
			return
		}
		r.b.command(fill(r.item.Picture, r.item.ID, key, ""), key, r.item.CommandTimeout(), func(stdout, stderr string, status int) {
			p := pictured{path: picturePath(config.LastLine(stdout), r.b.dir, r.b.envOf("HOME"))}
			if status != 0 {
				p = pictured{why: plainText(config.LastLine(stderr))}
				if p.why == "" {
					p.why = "no picture"
				}
			}
			r.pictured(key, p)
			next(i + 1)
		})
	}
	next(0)
}

// pictured keeps and shows the picture of the tiles of key that are still there.
func (r *rowTiles) pictured(key string, p pictured) {
	for i, k := range r.keys() {
		if k == key {
			r.pictures[key] = p
			r.places[i].picture.show(p)
		}
	}
}
