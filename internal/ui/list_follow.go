package ui

import (
	"context"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"gitlab.com/KopyTKG/spot/internal/config"
	"gitlab.com/KopyTKG/spot/internal/scheduler"
)

// rowsFollowed reports whether a list's rows come from somewhere they can be
// read from again while the dialog is open: a command, a mod or a parser.
func rowsFollowed(item config.Item) bool {
	return item.Type == "list" && item.Fed()
}

// noteOf says why a reading of the item's rows failed, and takes that away once
// one works again, unless something else is said by then.
func (b *builder) noteOf(item config.Item) func(note string) {
	said := item.Note // of the reading made before the dialog opened
	return func(note string) {
		if note != "" {
			b.report(note, 1)
		} else if said != "" && b.errLabel.Text() == said {
			b.report("", 0)
		}
		said = note
	}
}

// followList reads the rows of a list, or of tiles, again while the dialog is open: when
// every state is (F5, an action that stays, a switch), every refresh ms, and,
// for a mod's value, as the mod gives a new one. apply gets each reading; a
// reading that a later one has overtaken is dropped. stale drops the reading
// under way: what it says may be from before a switch of the list was flipped.
func (b *builder) followList(item config.Item, apply func(lines []string, rows []config.Row, note string)) (stale func()) {
	ctx, cancel := context.WithCancel(context.Background()) // a command still running when the dialog ends is stopped
	b.d.hooks = append(b.d.hooks, cancel)
	reads := 0
	reading, again := false, false
	var read func(queue bool)
	read = func(queue bool) {
		if reading { // one at a time; one asked for meanwhile comes after
			again = again || queue
			return
		}
		reading = true
		reads++
		n := reads
		check, env, dir, mods := b.cfg.Check, b.liveEnv(), b.dir, b.mods
		go func() {
			lines, rows, note := scheduler.FetchRows(ctx, check, item, env, dir, mods)
			coreglib.IdleAdd(func() {
				reading = false
				if b.d.done {
					return
				}
				if n == reads {
					apply(lines, rows, note)
				}
				if again {
					again = false
					read(true)
				}
			})
		}()
	}
	stale = func() {
		reads++
		if reading {
			again = true
		}
	}
	first := true
	b.refreshers = append(b.refreshers, func() {
		if first { // read before the dialog was drawn
			first = false
			if item.From != "" && item.Note != "" {
				b.report(item.Note, 1)
			}
			return
		}
		read(true)
	})
	b.every(item.Refresh, func() { read(false) }) // a slow command is not queued up
	b.watch(item, func(u config.ModUpdate) func() {
		var rows []config.Row
		note := u.Err
		if note == "" {
			var err error
			if rows, err = config.Rows(u.Result); err != nil {
				note = err.Error()
			} else if u.Warning != "" {
				for i := range rows { // an old value: no switch position of it is shown
					rows[i].State = nil
				}
				note = u.Warning
			}
		}
		return func() {
			reads++ // what is being read now is older than this
			apply(nil, rows, note)
		}
	})
	return stale
}

// spliceDiff makes the model show want, changing only the rows between what
// stayed at the start and at the end: the rest keep their widgets, and the
// list its scroll. It reports whether anything changed.
func spliceDiff(model *gtk.StringList, want []string) bool {
	n := int(model.NItems())
	have := make([]string, n)
	for i := range have {
		have[i] = model.String(uint(i))
	}
	p := 0
	for p < n && p < len(want) && have[p] == want[p] {
		p++
	}
	if p == n && p == len(want) {
		return false
	}
	s := 0
	for s < n-p && s < len(want)-p && have[n-1-s] == want[len(want)-1-s] {
		s++
	}
	model.Splice(uint(p), uint(n-p-s), want[p:len(want)-s])
	return true
}
