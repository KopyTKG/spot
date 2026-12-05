package ui

// A preview beside a list: a command run for the selected row, its output shown
// as text (or, for preview_type = "image", the picture it names). The row is
// only ever in SPOT_VALUE and SPOT_LABEL.

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"gitlab.com/KopyTKG/spot/internal/capture"
	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/shell"
)

const (
	previewDelay = 150      // ms the selection must rest
	previewMost  = 64 << 10 // bytes of output shown
	previewWidth = 360
)

var terminalCodes = regexp.MustCompile(`\x1b(\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|.)`)

// plainText makes what a command printed safe and tidy to show: colour codes and
// other control characters go.
func plainText(s string) string {
	if len(s) > previewMost {
		s = s[:previewMost] + "\n…"
	}
	s = terminalCodes.ReplaceAllString(strings.ToValidUTF8(s, "�"), "")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= ' ' && r != 0x7f && (r < 0x80 || r > 0x9f) {
			return r
		}
		return -1
	}, s)
}

type preview struct {
	b    *builder
	item config.Item
	view gtk.Widgetter

	text    *gtk.Label
	picture *pictureView

	shown   string // what is on screen or on its way, as label and value
	timer   coreglib.SourceHandle
	cancel  context.CancelFunc
	request int
}

func (b *builder) newPreview(item config.Item, height int) *preview {
	p := &preview{b: b, item: item}
	width := item.PreviewWidth
	if width <= 0 {
		width = previewWidth
	}
	scroll := gtk.NewScrolledWindow()
	scroll.AddCSSClass("spot-preview")
	scroll.SetSizeRequest(width, height)
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	if item.PreviewType == "image" {
		p.picture = newPictureView(height)
		scroll.SetChild(p.picture.box)
	} else {
		p.text = gtk.NewLabel("")
		p.text.AddCSSClass("spot-preview-text")
		p.text.SetXAlign(0)
		p.text.SetYAlign(0)
		p.text.SetWrap(true)
		p.text.SetWrapMode(pango.WrapWordChar)
		p.text.SetMaxWidthChars(20) // its width is the pane's, not its longest line's
		scroll.SetChild(p.text)
	}
	p.view = scroll
	b.d.hooks = append(b.d.hooks, p.stop)
	return p
}

func (p *preview) stop() {
	if p.timer != 0 {
		coreglib.SourceRemove(p.timer)
		p.timer = 0
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
}

func (p *preview) put(s string) {
	if p.picture != nil {
		p.picture.say(s)
	} else {
		p.text.SetText(s)
	}
}

// follow shows the preview of a row; ok is false when nothing is selected.
func (p *preview) follow(label, value string, outside, ok bool) {
	key := label + "\x00" + value
	if !ok || value == "" {
		key = ""
	}
	if key == p.shown {
		return
	}
	p.shown = key
	p.stop()
	p.request++
	switch {
	case key == "":
		p.put("")
		return
	case outside && !p.item.AllowLeadingDash && strings.HasPrefix(value, "-"):
		p.put("no preview: the row starts with a dash")
		return
	}
	n := p.request
	p.timer = coreglib.TimeoutAdd(previewDelay, func() bool {
		p.timer = 0
		p.run(n, label, value)
		return false
	})
}

func (p *preview) run(n int, label, value string) {
	ctx, cancel := context.WithTimeout(context.Background(), p.item.CommandTimeout())
	p.cancel = cancel
	env := append(slices.Clip(p.b.env), "SPOT_VALUE="+value, "SPOT_LABEL="+label)
	cmd, dir, check := p.item.Preview, p.b.dir, p.b.cfg.Check
	go func() {
		var out, errOut capture.Buffer
		c, err := shell.Command(ctx, check, cmd, env, dir)
		if err != nil {
			cancel()
			coreglib.IdleAdd(func() {
				if !p.b.d.done && n == p.request {
					p.put(plainText(err.Error()))
				}
			})
			return
		}
		c.Stdout, c.Stderr = &out, &errOut
		c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGKILL) }
		c.WaitDelay = 300 * time.Millisecond
		err = c.Run()
		timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
		cancel()
		stdout, stderr := out.String(), errOut.String()
		coreglib.IdleAdd(func() {
			if p.b.d.done || n != p.request {
				return // the selection has moved on
			}
			switch {
			case timedOut:
				p.put("no preview: it took too long")
			case err != nil && !errors.Is(err, exec.ErrWaitDelay) && stdout == "":
				p.put(plainText(strings.TrimSpace(stderr)))
			case p.picture != nil:
				p.picture.show(picturePath(config.LastLine(stdout), p.b.dir, p.b.envOf("HOME")))
			default:
				p.text.SetText(plainText(strings.TrimRight(stdout, "\n")))
			}
		})
	}()
}
